// Design: docs/architecture/ospf/ospf-4-component-config.md -- named network-instance OSPF config parsing and validation.
// Related: config_transaction.go -- multi-instance transaction parsing for sdk.ConfigTx.
// Related: register_interface_use.go -- InterfaceUse.InInstance reads instanceOSPFBlocks.

package ospf

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	keySegmentRouting     = "segment-routing"
	keyFastReroute        = "fast-reroute"
	keyOpaque             = "opaque"
	keyExtendedPrefix     = "extended-prefix"
	keyExtendedLink       = "extended-link"
	keyRouterAddress      = "router-address"
	keyRouterInformation  = "router-information"
	keyTrafficEngineering = "traffic-engineering"
	keyLDPSync            = "ldp-sync"
	keyIPsec              = "ipsec"
	keyInterfaces         = "interfaces"
	keyFilter             = "filter"
	keyFilterImport       = "import"
	modeTILFA             = "ti-lfa"

	featureSRName    = "OSPF Segment Routing"
	featureLDPName   = "OSPF LDP-IGP synchronization"
	featureIPsecName = "OSPFv3 IPsec (RFC 4552)"

	whyDefaultSR      = "MPLS label spaces and Segment Routing stay in the default network instance"
	whyDefaultOpaque  = "OSPF opaque consumers (Traffic Engineering, Router Information, Extended Prefix/Link, and Segment Routing) stay in the default network instance"
	whyDefaultLDPSync = "LDP runs in the default network instance only, so named network instances have no LDP session to synchronize with"
	whyDefaultIPsec   = "OSPFv3 IPsec kernel XFRM security associations and policies stay in the default network instance"
)

// instanceOSPFBlock is the `ospf` block of one named network instance.
type instanceOSPFBlock struct {
	instance string
	fields   map[string]any
	// path is the config path of the block, as an operator types it.
	path string
}

// instanceOSPFPath returns the operator config path for instance's `ospf` block.
func instanceOSPFPath(instance string) string {
	return ni.ConfigRoot + " " + ni.InstanceListKey + " " + configtext.QuoteCommandWord(instance) + " " + Namespace
}

// instanceOSPFBlocks returns the `ospf` block of each named network instance in
// root (a config in Tree.ToPluginMap form), in sorted key order.
func instanceOSPFBlocks(root map[string]any) []instanceOSPFBlock {
	var blocks []instanceOSPFBlock
	for _, entry := range configvalue.ListEntries(configvalue.Section(ni.ConfigRoot, root)[ni.InstanceListKey]) {
		fields := configvalue.Section(Namespace, entry.Fields)
		if fields == nil {
			continue
		}
		blocks = append(blocks, instanceOSPFBlock{
			instance: entry.Key,
			fields:   fields,
			path:     instanceOSPFPath(entry.Key),
		})
	}
	return blocks
}

// instanceRouterIDSource reads only the VRF device and member interfaces of one
// named Ze network instance so Router ID derivation never reads addresses from
// the default instance or another network instance. When the live kernel VRF
// does not yet hold an IPv4 address (offline validation or a commit creating
// the VRF alongside OSPF), it falls back to the candidate interface config for
// members alone.
type instanceRouterIDSource struct {
	instance  string
	members   []string
	delivered []configSection
}

// Interfaces lists the interfaces belonging to s.instance.
func (s instanceRouterIDSource) Interfaces() ([]iface.InterfaceInfo, error) {
	infos, err := iface.ListInstanceInterfaces(s.instance)
	if err == nil {
		if _, ok := deriveRouterIDFromInterfaces(infos); ok {
			return infos, nil
		}
	}
	if len(s.members) > 0 {
		ifaceSections := make([]sdk.ConfigSection, 0, 1)
		for _, sec := range s.delivered {
			if sec.Root == iface.ConfigRoot {
				ifaceSections = append(ifaceSections, sdk.ConfigSection{Root: sec.Root, Data: sec.Data})
			}
		}
		if len(ifaceSections) > 0 {
			configured, cfgErr := iface.ConfiguredInstanceInterfaces(ifaceSections, s.members)
			if cfgErr != nil {
				return nil, cfgErr
			}
			if len(configured) > 0 {
				return configured, nil
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return infos, nil
}

// parseInstanceOSPFSection parses and validates one `network/instance/*/ospf`
// config section. It returns present=false when the section carries an empty
// payload indicating removal of the instance's OSPF block.
func parseInstanceOSPFSection(
	section sdk.ConfigSection,
	delivered []configSection,
	policyCfg map[string]any,
) (ospfInstanceTxConfig, bool, error) {
	if section.NetworkInstance == "" {
		return ospfInstanceTxConfig{}, false, opererr.New(
			"network instance ospf: delivered section names no network instance",
			"an OSPF network-instance section must identify which named network instance owns it",
			"configure OSPF under network instance <name> ospf",
		)
	}
	if section.NetworkInstance == ni.DefaultName {
		return ospfInstanceTxConfig{}, false, opererr.New(
			"network instance "+section.NetworkInstance+" ospf: the default network instance cannot use a named-instance OSPF section",
			"default-instance OSPF lives at top-level ospf, not under network instance",
			"configure default-instance OSPF at top-level ospf",
		)
	}
	if section.Data == "" {
		return ospfInstanceTxConfig{}, false, nil
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(section.Data), &data); err != nil {
		return ospfInstanceTxConfig{}, false, fmt.Errorf("ospf: invalid config JSON for network instance %q: %w", section.NetworkInstance, err)
	}
	blocks := instanceOSPFBlocks(data)
	if len(blocks) == 0 {
		return ospfInstanceTxConfig{}, false, nil
	}
	if len(blocks) > 1 {
		return ospfInstanceTxConfig{}, false, fmt.Errorf("ospf: the section of network instance %q holds %d ospf blocks", section.NetworkInstance, len(blocks))
	}
	block := blocks[0]
	if block.instance != section.NetworkInstance {
		return ospfInstanceTxConfig{}, false, fmt.Errorf("ospf: the section of network instance %q holds the ospf block of %q", section.NetworkInstance, block.instance)
	}
	if err := ni.ValidateTableID(section.NetworkInstance, section.Table); err != nil {
		return ospfInstanceTxConfig{}, false, err
	}
	if err := refuseInstanceDefaultOnlyFeatures(block); err != nil {
		return ospfInstanceTxConfig{}, false, err
	}
	cfg, err := parseOSPFBlock(block.fields, instanceRouterIDSource{
		instance:  block.instance,
		members:   section.Interfaces,
		delivered: delivered,
	})
	if err != nil {
		return ospfInstanceTxConfig{}, false, fmt.Errorf("%s: %w", block.path, err)
	}
	if err := validateConfigWithPath(cfg, block.path); err != nil {
		return ospfInstanceTxConfig{}, false, fmt.Errorf("%s: %w", block.path, err)
	}
	if err := checkBFDOptInsWithPath(cfg, block.path, delivered); err != nil {
		return ospfInstanceTxConfig{}, false, err
	}
	if err := checkUnnumberedNetworkTypesWithPath(cfg, block.path, delivered); err != nil {
		return ospfInstanceTxConfig{}, false, err
	}
	export, err := parseExportChainForBlock(block.path, block.fields, policyCfg)
	if err != nil {
		return ospfInstanceTxConfig{}, false, err
	}
	return ospfInstanceTxConfig{
		instance:   block.instance,
		table:      section.Table,
		interfaces: slices.Clone(section.Interfaces),
		cfg:        cfg,
		export:     export,
	}, true, nil
}

// refuseInstanceDefaultOnlyFeatures refuses every default-instance-only OSPF
// extension configured inside a named network instance (spec-vrf-4f AC-5, P-11,
// AC-28), naming the full operator path, why the feature runs in the default
// instance only, and the exact delete fix command.
func refuseInstanceDefaultOnlyFeatures(block instanceOSPFBlock) error {
	if _, set := block.fields[keySegmentRouting]; set {
		return refuseInstanceFeature(block.path+" "+keySegmentRouting, featureSRName, whyDefaultSR)
	}
	if frr, ok := block.fields[keyFastReroute].(map[string]any); ok {
		if configString(frr["mode"]) == modeTILFA {
			return refuseInstanceFeature(
				block.path+" "+keyFastReroute+" mode",
				"OSPF fast-reroute mode ti-lfa",
				"TI-LFA requires Segment Routing MPLS repair labels, which stay in the default network instance; base fast-reroute mode lfa runs in named instances",
			)
		}
	}
	if configBool(block.fields[keyOpaque], false) {
		return refuseInstanceFeature(block.path+" "+keyOpaque, "OSPF opaque-LSA origination", whyDefaultOpaque)
	}
	if configBool(block.fields[keyExtendedPrefix], false) {
		return refuseInstanceFeature(block.path+" "+keyExtendedPrefix, "OSPF extended-prefix origination", whyDefaultOpaque)
	}
	if configBool(block.fields[keyExtendedLink], false) {
		return refuseInstanceFeature(block.path+" "+keyExtendedLink, "OSPF extended-link origination", whyDefaultOpaque)
	}
	if configString(block.fields[keyRouterAddress]) != "" {
		return refuseInstanceFeature(block.path+" "+keyRouterAddress, "OSPF Traffic Engineering router-address", whyDefaultOpaque)
	}
	if _, set := block.fields[keyRouterInformation]; set {
		return refuseInstanceFeature(block.path+" "+keyRouterInformation, "OSPF Router Information LSA origination", whyDefaultOpaque)
	}
	if filter, ok := block.fields[keyFilter].(map[string]any); ok {
		if _, set := filter[keyFilterImport]; set {
			return refuseInstanceFeature(
				block.path+" "+keyFilter+" "+keyFilterImport,
				"OSPF Loc-RIB import filtering",
				"per-instance Loc-RIB import policy is not supported; configure filter export for redistributed routes instead",
			)
		}
	}
	if err := refuseInstanceInterfaceFeatures(block.fields, block.path); err != nil {
		return err
	}
	return refuseInstanceAddressFamilyFeatures(block.fields, block.path)
}

func refuseInstanceInterfaceFeatures(section map[string]any, basePath string) error {
	ifaces := configvalue.Section(keyInterfaces, section)
	for _, entry := range configvalue.ListEntries(ifaces[labelInterface]) {
		ifPath := basePath + " " + keyInterfaces + " " + labelInterface + " " + configtext.QuoteCommandWord(entry.Key)
		if _, set := entry.Fields[keyTrafficEngineering]; set {
			return refuseInstanceFeature(ifPath+" "+keyTrafficEngineering, "OSPF Traffic Engineering", whyDefaultOpaque)
		}
		if _, set := entry.Fields[keyLDPSync]; set {
			return refuseInstanceFeature(ifPath+" "+keyLDPSync, featureLDPName, whyDefaultLDPSync)
		}
		if _, set := entry.Fields[keyIPsec]; set {
			return refuseInstanceFeature(ifPath+" "+keyIPsec, featureIPsecName, whyDefaultIPsec)
		}
	}
	return nil
}

func refuseInstanceAddressFamilyFeatures(section map[string]any, basePath string) error {
	families := configvalue.Section(keywordAddressFamily, section)
	for _, family := range addressFamilyBlocks {
		afFields := configvalue.Section(family, families)
		if afFields == nil {
			continue
		}
		afPath := basePath + " " + keywordAddressFamily + " " + family
		if _, set := afFields[keySegmentRouting]; set {
			return refuseInstanceFeature(afPath+" "+keySegmentRouting, featureSRName, whyDefaultSR)
		}
		if err := refuseInstanceInterfaceFeatures(afFields, afPath); err != nil {
			return err
		}
	}
	return nil
}

func refuseInstanceFeature(path, feature, why string) error {
	return opererr.New(
		path+": "+feature+" runs in the default network instance only",
		why,
		"delete "+path,
	)
}
