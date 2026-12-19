// Design: docs/architecture/bgp/filter-irr.md -- IRR filter config at boot and on reload
// Related: filter_irr.go -- handleConfigure, the one place a config becomes the filter's state

package filter_irr

import (
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// irrDelivery is the one root the filter reads: the bgp root, whose peers and
// chains decide which lists are enforced. The IRR server, the PeeringDB URL and
// the refresh period are the irr plugin's config (system irr), not the
// filter's.
type irrDelivery struct {
	bgp map[string]any
}

// newIRRConfigTx is the filter's side of the config transaction: the bgp root
// is its config, handleConfigure installs it, and the SDK keeps the verified
// candidate and the replaced config for rollback. Before any install the
// filter runs no config, which handleConfigure(irrDelivery{}) restores.
func newIRRConfigTx(plug *irrPlugin) *sdk.ConfigTx[irrDelivery] {
	return sdk.NewConfigTx(irrDelivery{}, parseIRRSections, func(cfg irrDelivery) error {
		if _, available := plug.restore.Generation(); available {
			plug.handleConfigure(cfg)
		}
		return nil
	})
}

func parseIRRSections(sections []sdk.ConfigSection) (irrDelivery, bool, error) {
	return configjson.BGPSectionParser(pluginName, errFilterIrrInvalidBgpConfigJson, parseIRRDelivery)(sections)
}

// parseIRRDelivery validates the bgp root for handleConfigure. It refuses any
// peer or group session irr as-set that fails irr.ValidateASSetName
// (exact-or-reject, AC-34), and any import chain entry that names this plugin
// with a filter it does not serve.
func parseIRRDelivery(bgpCfg map[string]any) (irrDelivery, error) {
	if err := validateIRRASSetConfig(bgpCfg); err != nil {
		return irrDelivery{}, err
	}
	if err := refuseBadReferences(bgpCfg); err != nil {
		return irrDelivery{}, err
	}
	return irrDelivery{bgp: bgpCfg}, nil
}

// verifyIRRConfig is the plugin's side-effect-free in-process config verifier,
// run by `ze config validate` and commit without starting the plugin. It
// executes the same parser as Stage 2 configure and reload verify.
func verifyIRRConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseIRRSections(sections)
	return err
}
