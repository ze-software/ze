// Design: docs/architecture/bgp/filter-irr.md -- IRR filter config at boot and on reload
// Related: state.go -- handleConfigure, the one place a config becomes the filter's state
// Related: window.go -- the configurations kept until the engine completes a transaction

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

// irrTransaction drives the SDK's transaction and the window of kept
// configurations together, because config-apply carries no transaction id: an
// apply opens an entry, config-committed or config-rollback names it, and
// config-complete decides it (completeTransaction). The SDK runs its methods one
// at a time, in the order the engine sends the callbacks.
type irrTransaction struct {
	plug   *irrPlugin
	config *sdk.ConfigTx[irrDelivery]
}

// register binds the reload callbacks. config-complete is the restore owner's
// callback too, so registerRestore binds it. It MUST be called before Run.
func (tx irrTransaction) register(p *sdk.Plugin) {
	p.OnConfigVerify(tx.verify)
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return tx.apply() })
	p.OnConfigCommitted(func(id string) error {
		tx.committed(id)
		return nil
	})
	p.OnConfigRollback(tx.rollback)
}

func (tx irrTransaction) verify(sections []sdk.ConfigSection) error {
	if err := tx.plug.refuseFullWindow(); err != nil {
		return err
	}
	return tx.config.Verify(sections)
}

func (tx irrTransaction) apply() error {
	plug := tx.plug
	plug.mu.Lock()
	plug.window.begin(plug.config)
	plug.mu.Unlock()
	err := tx.config.Apply()
	if err == nil {
		return nil
	}
	plug.mu.Lock()
	plug.window.abandon()
	plug.mu.Unlock()
	return err
}

func (tx irrTransaction) committed(id string) {
	tx.plug.mu.Lock()
	defer tx.plug.mu.Unlock()
	tx.plug.window.name(id)
}

func (tx irrTransaction) rollback(id string) error {
	plug := tx.plug
	plug.mu.Lock()
	plug.window.undo(id)
	plug.mu.Unlock()
	err := tx.config.Rollback()
	plug.mu.Lock()
	plug.window.undid()
	plug.mu.Unlock()
	return err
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
