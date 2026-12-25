// Design: docs/architecture/ospf/ospf-4-component-config.md -- one transaction owns runtime and export undo.
// Related: register.go -- runOSPFEngine installs this value through sdk.ConfigTx.
// Related: instance_config.go -- named network-instance OSPF section parsing and validation.
package ospf

import (
	"fmt"

	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// ospfInstanceTxConfig is one named network instance's parsed OSPF
// configuration, compiled export chain, kernel routing table ID, and member
// interfaces.
type ospfInstanceTxConfig struct {
	instance   string
	table      uint32
	interfaces []string
	cfg        ospfConfig
	export     exportChainConfig
}

// ospfTransactionConfig is one parsed multi-instance configuration, including
// the default-instance config, its export chain compiled against the delivered
// policy section, and every configured named network instance's parsed config.
// Its zero describes an idle plugin with no export chain, no Segment Routing,
// and no named instances; installed values come from parseOSPFTransactionSections.
// sections is the validated delivery applySRConfig reads default-instance
// Segment Routing blocks from.
type ospfTransactionConfig struct {
	hasDefault bool
	cfg        ospfConfig
	export     exportChainConfig
	sections   []configSection
	instances  map[string]ospfInstanceTxConfig
}

// installSegmentRouting makes next the Segment Routing config the engines read, in
// place of running's. It MUST run before the engines are configured or reconciled
// from next: their self-origination, Adj-SIDs and SPF runs all read srWire, which
// is keyed by Router ID.
func installSegmentRouting(running, next *ospfTransactionConfig) {
	if running.cfg.RouterID != next.cfg.RouterID {
		srWire.set(running.cfg.RouterID, sr.SRConfig{})
	}
	applySRConfig(next.sections, next.cfg)
}

// parseOSPFTransactionSections changes no state. A delivered empty OSPF section
// (top-level or named instance) means removal and therefore remains present; no
// delivered OSPF root means the transaction has nothing to install. ConfigReads
// supplies the matching policy, BFD and interface roots whenever a change in any
// of them reaches OSPF. A start, a reload, and `ze config validate` all parse
// here, so they refuse the same configurations.
func parseOSPFTransactionSections(sections []sdk.ConfigSection) (ospfTransactionConfig, bool, error) {
	var (
		hasDefault   bool
		hasInstances bool
	)
	for _, section := range sections {
		switch section.Root {
		case Namespace:
			hasDefault = true
		case instanceRoot:
			hasInstances = true
		}
	}
	if !hasDefault && !hasInstances {
		return ospfTransactionConfig{}, false, nil
	}
	delivered := sdkConfigSections(sections)
	policyCfg, err := extractPolicyConfig(delivered)
	if err != nil {
		return ospfTransactionConfig{}, true, err
	}

	result := ospfTransactionConfig{hasDefault: hasDefault, sections: delivered}
	if hasDefault {
		cfg, err := parseOSPFConfig(delivered, systemRouterIDSource{})
		if err != nil {
			return ospfTransactionConfig{}, true, err
		}
		if err := validateConfig(cfg); err != nil {
			return ospfTransactionConfig{}, true, err
		}
		if err := checkBFDOptIns(cfg, delivered); err != nil {
			return ospfTransactionConfig{}, true, err
		}
		if err := checkUnnumberedNetworkTypes(cfg, delivered); err != nil {
			return ospfTransactionConfig{}, true, err
		}
		if err := validateSRConfig(delivered); err != nil {
			return ospfTransactionConfig{}, true, err
		}
		export, err := parseExportChain(delivered)
		if err != nil {
			return ospfTransactionConfig{}, true, err
		}
		result.cfg = cfg
		result.export = export
	}

	if hasInstances {
		instances := make(map[string]ospfInstanceTxConfig)
		for _, section := range sections {
			if section.Root != instanceRoot {
				continue
			}
			instCfg, present, err := parseInstanceOSPFSection(section, delivered, policyCfg)
			if err != nil {
				return ospfTransactionConfig{}, true, err
			}
			if !present {
				continue
			}
			if _, dup := instances[instCfg.instance]; dup {
				return ospfTransactionConfig{}, true, fmt.Errorf("ospf: duplicate config section for network instance %q", instCfg.instance)
			}
			instances[instCfg.instance] = instCfg
		}
		if len(instances) > 0 {
			result.instances = instances
		}
	}
	return result, true, nil
}
