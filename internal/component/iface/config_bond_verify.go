// Design: docs/features/interfaces.md -- Bond interface verification rules
// Related: bond.go -- BondSpec and parser
// Related: register.go -- parseAndVerifyIfaceSections calls verifyBonds

package iface

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	bondAggregatorPrefix   = "bond "
	bridgeAggregatorPrefix = "bridge "
	bondCLIPathPrefix      = "interface bond "
	ethernetCLIPathPrefix  = "interface ethernet "
)

// verifyBonds checks bond configuration invariants shared by commit, reload,
// daemon boot, and `ze config validate`. Every refusal is an *opererr.Error
// naming the CLI path, why it is refused, and the exact fix command.
func verifyBonds(cfg *ifaceConfig) error {
	if cfg == nil {
		return nil
	}
	if len(cfg.Bond) == 0 {
		return nil
	}

	ethByName := make(map[string]*ifaceEntry, len(cfg.Ethernet))
	for i := range cfg.Ethernet {
		ethByName[cfg.Ethernet[i].Name] = &cfg.Ethernet[i]
	}

	vethPeers := make(map[string]struct{}, len(cfg.Veth))
	for i := range cfg.Veth {
		if cfg.Veth[i].Peer != "" {
			vethPeers[cfg.Veth[i].Peer] = struct{}{}
		}
	}

	memberOwner := collectBridgeMemberOwners(cfg)

	bonds := make([]*bondEntry, len(cfg.Bond))
	for i := range cfg.Bond {
		bonds[i] = &cfg.Bond[i]
	}
	slices.SortFunc(bonds, func(a, b *bondEntry) int {
		return strings.Compare(a.Name, b.Name)
	})

	for _, b := range bonds {
		if err := verifyBondEntry(cfg, b, ethByName, vethPeers, memberOwner); err != nil {
			return err
		}
	}
	return nil
}

func collectBridgeMemberOwners(cfg *ifaceConfig) map[string]string {
	owners := make(map[string]string)
	bridges := make([]*bridgeEntry, len(cfg.Bridge))
	for i := range cfg.Bridge {
		bridges[i] = &cfg.Bridge[i]
	}
	slices.SortFunc(bridges, func(a, b *bridgeEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	for _, br := range bridges {
		owner := bridgeAggregatorPrefix + br.Name
		for _, member := range br.Members {
			if _, exists := owners[member]; !exists {
				owners[member] = owner
			}
		}
	}
	return owners
}

func verifyBondEntry(
	cfg *ifaceConfig,
	b *bondEntry,
	ethByName map[string]*ifaceEntry,
	vethPeers map[string]struct{},
	memberOwner map[string]string,
) error {
	bondPath := bondCLIPathPrefix + b.Name

	if b.MatchMAC != "" {
		return opererr.New(
			bondPath+" mac match is not supported",
			"a bond is a virtual device and has no permanent hardware MAC address to match",
			"delete "+bondPath+" mac match",
		)
	}
	if err := verifyBondModeLeaves(b, bondPath); err != nil {
		return err
	}
	if err := verifyBondNumericBounds(b, bondPath); err != nil {
		return err
	}
	if cfg.Backend == vppBackendName {
		if err := verifyBondVPPHashPolicy(b, bondPath); err != nil {
			return err
		}
	}
	return verifyBondMembers(cfg, b, bondPath, ethByName, vethPeers, memberOwner)
}

func bondHasLACPConfig(spec *BondSpec) bool {
	if spec.LACPSet {
		return true
	}
	if spec.LACPRateSet {
		return true
	}
	if spec.LACPModeSet {
		return true
	}
	if spec.LACPSystemPrioritySet {
		return true
	}
	return spec.LACPSelectSet
}

func bondModeUsesHashPolicy(mode BondMode) bool {
	switch mode {
	case BondMode8023AD, BondModeBalanceXOR:
		return true
	case BondModeUnspecified, BondModeActiveBackup, BondModeBroadcast, BondModeBalanceRR:
		return false
	default:
		panic("BUG: iface: unknown BondMode")
	}
}

func verifyBondModeLeaves(b *bondEntry, bondPath string) error {
	modeName := b.Spec.Mode.String()
	if modeName == "" {
		modeName = BondMode8023AD.String()
	}

	if bondHasLACPConfig(&b.Spec) && b.Spec.Mode != BondMode8023AD {
		return opererr.New(
			bondPath+" lacp is only valid when mode is 802.3ad (current mode: "+modeName+")",
			"LACP negotiation settings apply only to IEEE 802.3ad dynamic link aggregation",
			"delete "+bondPath+" lacp",
		)
	}
	if b.Spec.Primary != "" && b.Spec.Mode != BondModeActiveBackup {
		return opererr.New(
			bondPath+" primary is only valid when mode is active-backup (current mode: "+modeName+")",
			"only active-backup mode selects a preferred primary member",
			"delete "+bondPath+" primary",
		)
	}
	if b.Spec.PrimaryReselectSet && b.Spec.Mode != BondModeActiveBackup {
		return opererr.New(
			bondPath+" primary-reselect is only valid when mode is active-backup (current mode: "+modeName+")",
			"only active-backup mode reselects a preferred primary member",
			"delete "+bondPath+" primary-reselect",
		)
	}
	if b.Spec.Primary != "" && !slices.Contains(b.Members, b.Spec.Primary) {
		var tb textbuf.Buffer
		tb.Str(bondPath).Str(" primary ").Str(b.Spec.Primary).Str(" is not listed in bond ").Str(b.Name).Str(" member")
		return opererr.New(
			tb.String(),
			"the primary member must be enslaved to the bond it serves",
			"set "+bondPath+" member "+b.Spec.Primary,
		)
	}
	if b.Spec.HashPolicySet && !bondModeUsesHashPolicy(b.Spec.Mode) {
		return opererr.New(
			bondPath+" hash-policy is only valid for modes 802.3ad and balance-xor (current mode: "+modeName+")",
			"mode "+modeName+" does not hash transmit packets across members",
			"delete "+bondPath+" hash-policy",
		)
	}
	return nil
}

func verifyBondNumericBounds(b *bondEntry, bondPath string) error {
	memberCount := len(b.Members)
	if memberCount > 0 && int(b.Spec.MinLinks) > memberCount {
		var problem textbuf.Buffer
		problem.Str(bondPath).Str(" min-links ").Int(int64(b.Spec.MinLinks)).Str(" exceeds configured member count ").Int(int64(memberCount))
		var fix textbuf.Buffer
		fix.Str("set ").Str(bondPath).Str(" min-links ").Int(int64(memberCount))
		return opererr.New(
			problem.String(),
			"a bond with fewer configured members than min-links can never bring carrier up",
			fix.String(),
		)
	}
	if b.Spec.LACPSystemPrioritySet && b.Spec.LACPSystemPriority < 1 {
		return opererr.New(
			bondPath+" lacp system-priority 0 is outside range 1..65535",
			"IEEE 802.3ad requires a nonzero 16-bit actor system priority",
			"set "+bondPath+" lacp system-priority "+strconv.Itoa(int(defaultBondLACPSystemPriority)),
		)
	}
	if b.Spec.Miimon > 0 {
		if err := verifyBondDelayMultiple(bondPath, "up-delay", b.Spec.UpDelay, b.Spec.Miimon); err != nil {
			return err
		}
		if err := verifyBondDelayMultiple(bondPath, "down-delay", b.Spec.DownDelay, b.Spec.Miimon); err != nil {
			return err
		}
	}
	return nil
}

func verifyBondDelayMultiple(bondPath, leaf string, delay, miimon uint32) error {
	if delay%miimon == 0 {
		return nil
	}
	nearest := (delay / miimon) * miimon
	var problem textbuf.Buffer
	problem.Str(bondPath).Byte(' ').Str(leaf).Byte(' ').Int(int64(delay)).Str(" is not a multiple of miimon ").Int(int64(miimon))
	var fix textbuf.Buffer
	fix.Str("set ").Str(bondPath).Byte(' ').Str(leaf).Byte(' ').Int(int64(nearest))
	return opererr.New(
		problem.String(),
		"Linux MII link monitoring evaluates "+leaf+" on miimon polling intervals",
		fix.String(),
	)
}

func verifyBondVPPHashPolicy(b *bondEntry, bondPath string) error {
	switch b.Spec.HashPolicy {
	case BondHashPolicyUnspecified, BondHashPolicyLayer2, BondHashPolicyLayer23, BondHashPolicyLayer34:
		return nil
	case BondHashPolicyEncap23, BondHashPolicyEncap34, BondHashPolicyVLANSrcMAC:
		policy := b.Spec.HashPolicy.String()
		return opererr.New(
			bondPath+" hash-policy "+policy+" is not supported on backend vpp",
			"VPP bonding supports only layer2, layer2+3, and layer3+4 transmit hash policies",
			"set "+bondPath+" hash-policy layer2+3",
		)
	default:
		panic("BUG: iface: unknown BondHashPolicy")
	}
}

func verifyBondMembers(
	cfg *ifaceConfig,
	b *bondEntry,
	bondPath string,
	ethByName map[string]*ifaceEntry,
	vethPeers map[string]struct{},
	memberOwner map[string]string,
) error {
	owner := bondAggregatorPrefix + b.Name
	seenInBond := make(map[string]struct{}, len(b.Members))

	for _, member := range b.Members {
		if _, dupSelf := seenInBond[member]; dupSelf {
			continue
		}
		seenInBond[member] = struct{}{}

		if kind := bondMemberNonEthernetKind(cfg, member, vethPeers); kind != "" {
			return opererr.New(
				bondPath+" member "+member+" is a "+kind+" interface; only ethernet interfaces can be bond members",
				"link aggregation enslaves ethernet entries only",
				"delete "+bondPath+" member "+member,
			)
		}
		if prevOwner, taken := memberOwner[member]; taken {
			return opererr.New(
				"interface "+member+" is listed as a member of both "+prevOwner+" and "+owner,
				"a kernel interface can belong to only one bond or bridge aggregator at a time",
				"delete "+bondPath+" member "+member,
			)
		}
		memberOwner[member] = owner

		if eth, ok := ethByName[member]; ok {
			if err := verifyBondMemberOptions(b.Name, eth); err != nil {
				return err
			}
		}
	}
	return nil
}

func bondMemberNonEthernetKind(cfg *ifaceConfig, member string, vethPeers map[string]struct{}) string {
	kind := cfg.ifaceType(member)
	if kind == zeTypeEthernet {
		return ""
	}
	if kind != "" {
		return kind
	}
	if _, isPeer := vethPeers[member]; isPeer {
		return "veth peer"
	}
	if isDeclaredVLANUnit(cfg, member) {
		return "VLAN unit"
	}
	return ""
}

func isDeclaredVLANUnit(cfg *ifaceConfig, name string) bool {
	parent, suffix, ok := strings.Cut(name, ".")
	if !ok {
		return false
	}
	vid, err := strconv.Atoi(suffix)
	if err != nil {
		return false
	}
	if vid <= 0 {
		return false
	}
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.Entries == nil {
			continue
		}
		for _, entry := range kind.Entries(cfg) {
			if entry.Name != parent {
				continue
			}
			for i := range entry.Units {
				if entry.Units[i].VLANID == vid {
					return true
				}
			}
		}
	}
	return false
}

func verifyBondMemberOptions(bondName string, eth *ifaceEntry) error {
	ethPath := ethernetCLIPathPrefix + eth.Name
	why := "the bond owns link settings for all enslaved members"
	if eth.MTU > 0 {
		return opererr.New(
			ethPath+" mtu is not permitted while "+eth.Name+" is a member of bond "+bondName,
			why,
			"delete "+ethPath+" mtu",
		)
	}
	if eth.MACAddress != "" {
		return opererr.New(
			ethPath+" mac address is not permitted while "+eth.Name+" is a member of bond "+bondName,
			why,
			"delete "+ethPath+" mac address",
		)
	}
	if len(eth.Units) == 0 {
		return nil
	}

	units := make([]unitEntry, len(eth.Units))
	copy(units, eth.Units)
	slices.SortFunc(units, func(a, b unitEntry) int {
		return strings.Compare(a.Label, b.Label)
	})
	u := &units[0]
	unitPath := ethPath + " unit " + u.Label
	offending := unitPath
	if suffix := bondMemberUnitOptionSuffix(u); suffix != "" {
		offending = unitPath + " " + suffix
	}
	return opererr.New(
		offending+" is not permitted while "+eth.Name+" is a member of bond "+bondName,
		"addresses, VLAN units, and DHCP live on the bond rather than on an enslaved member",
		"delete "+offending,
	)
}

func bondMemberUnitOptionSuffix(u *unitEntry) string {
	if u.VLANID > 0 {
		return "vlan-id"
	}
	if u.IPv4 != nil {
		if suffix := bondMemberIPv4Suffix(u.IPv4); suffix != "" {
			return suffix
		}
	}
	if u.IPv6 != nil {
		if suffix := bondMemberIPv6Suffix(u.IPv6); suffix != "" {
			return suffix
		}
	}
	if u.MirrorIngress != "" {
		return "mirror"
	}
	if u.MirrorEgress != "" {
		return "mirror"
	}
	if u.MPLSEnable != nil {
		return "mpls"
	}
	if len(u.SysctlProfiles) > 0 {
		return "sysctl-profile"
	}
	if u.CoSRef.unit != "" {
		return "class-of-service"
	}
	if u.RoutePrioritySet {
		return "route-priority"
	}
	return ""
}

func bondMemberIPv4Suffix(v4 *ipv4Settings) string {
	if len(v4.Addresses) > 0 {
		return "ipv4 address"
	}
	if v4.DHCP != nil {
		return "ipv4 dhcp"
	}
	if v4.Unnumbered != "" {
		return "ipv4 unnumbered"
	}
	return neighborTokenIPv4
}

func bondMemberIPv6Suffix(v6 *ipv6Settings) string {
	if len(v6.Addresses) > 0 {
		return "ipv6 address"
	}
	if v6.DHCPv6 != nil {
		return "ipv6 dhcpv6"
	}
	if len(v6.DelegatedPrefixes) > 0 {
		return "ipv6 delegated-prefix"
	}
	if v6.RouterAdvertisement != nil {
		return "ipv6 router-advertisement"
	}
	return "ipv6"
}
