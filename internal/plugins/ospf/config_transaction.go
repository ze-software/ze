// Design: docs/architecture/ospf/ospf-4-component-config.md -- one transaction owns runtime and export undo.
// Related: register.go -- runOSPFEngine installs this value through sdk.ConfigTx.
package ospf

import (
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// ospfTransactionConfig is one parsed configuration, including the export chain
// compiled against its delivered policy section. Its zero describes an idle
// plugin with no export chain and no Segment Routing; installed values come from
// the section parser. sections is the validated delivery applySRConfig reads the
// Segment Routing blocks from.
type ospfTransactionConfig struct {
	cfg      ospfConfig
	export   exportChainConfig
	sections []configSection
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
// means removal and therefore remains present; no delivered OSPF root means the
// transaction has nothing to install. ConfigReads supplies the matching policy,
// BFD and interface roots whenever a change in any of them reaches OSPF. A start
// and a reload both parse here, so they refuse the same configurations.
func parseOSPFTransactionSections(sections []sdk.ConfigSection) (ospfTransactionConfig, bool, error) {
	present := false
	for _, section := range sections {
		if section.Root == Namespace {
			present = true
			break
		}
	}
	if !present {
		return ospfTransactionConfig{}, false, nil
	}
	delivered := sdkConfigSections(sections)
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
	return ospfTransactionConfig{cfg: cfg, export: export, sections: delivered}, true, nil
}
