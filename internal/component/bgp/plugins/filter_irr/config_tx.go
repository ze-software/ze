// Design: docs/architecture/bgp/filter-irr.md -- IRR filter config at boot and on reload
// Related: state.go -- handleConfigure, the one place a config becomes the filter's state
// Related: window.go -- the configurations kept until the engine completes a transaction

package filter_irr

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// irrDelivery is the complete BGP configuration snapshot across the default
// routing instance and all configured named network instances. The IRR server,
// the PeeringDB URL and the refresh period are the irr plugin's config (system
// irr), not the filter's.
type irrDelivery struct {
	bgp       map[string]any
	instances map[string]map[string]any
}

func (d irrDelivery) clone() irrDelivery {
	out := irrDelivery{bgp: d.bgp}
	if len(d.instances) > 0 {
		out.instances = maps.Clone(d.instances)
	}
	return out
}

// newIRRConfigTx is the filter's side of the config transaction: the bgp root
// and network/instance/*/bgp roots are its config, handleConfigure installs
// them, and the SDK keeps the verified candidate and the replaced config for
// rollback. Before any install the filter runs no config, which
// handleConfigure(irrDelivery{}) restores.
func newIRRConfigTx(plug *irrPlugin) *sdk.ConfigTx[irrDelivery] {
	return sdk.NewConfigTx(irrDelivery{}, func(sections []sdk.ConfigSection) (irrDelivery, bool, error) {
		return parseIRRSectionsWithPrevious(sections, plug.committedDelivery())
	}, func(cfg irrDelivery) error {
		if _, available := plug.restore.Generation(); available {
			plug.handleConfigure(cfg)
		}
		return nil
	})
}

func (plug *irrPlugin) committedDelivery() irrDelivery {
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	return plug.lastDelivery.clone()
}

func (plug *irrPlugin) setPendingTxInstances(names []string) {
	plug.mu.Lock()
	plug.pendingTxInstances = names
	plug.mu.Unlock()
}

func (plug *irrPlugin) takePendingTxInstancesLocked() []string {
	names := plug.pendingTxInstances
	plug.pendingTxInstances = nil
	if len(names) == 0 {
		return []string{""}
	}
	return names
}

func touchedInstancesFromSections(sections []sdk.ConfigSection) []string {
	seen := make(map[string]struct{}, len(sections))
	var names []string
	for _, s := range sections {
		switch s.Root {
		case configRootBGP:
			if _, ok := seen[""]; !ok {
				seen[""] = struct{}{}
				names = append(names, "")
			}
		case instanceRootBGP:
			name := normalizeNetworkInstance(s.NetworkInstance)
			if name == "" {
				continue
			}
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names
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
	if err := tx.config.Verify(sections); err != nil {
		return err
	}
	tx.plug.setPendingTxInstances(touchedInstancesFromSections(sections))
	return nil
}

func (tx irrTransaction) apply() error {
	plug := tx.plug
	plug.mu.Lock()
	touched := plug.takePendingTxInstancesLocked()
	opened := make([]*irrInstanceState, 0, len(touched))
	created := make(map[string]struct{})
	for _, name := range touched {
		if name != "" && plug.instanceStateLocked(name) == nil {
			created[name] = struct{}{}
		}
		st := plug.ensureInstanceStateLocked(name)
		st.window.begin(st.config)
		opened = append(opened, st)
	}
	plug.mu.Unlock()
	err := tx.config.Apply()
	if err == nil {
		return nil
	}
	plug.mu.Lock()
	for _, st := range opened {
		st.window.abandon()
		if _, wasCreated := created[st.name]; wasCreated && st.config == nil {
			plug.removeInstanceStateLocked(st.name)
		}
	}
	plug.mu.Unlock()
	return err
}

func (tx irrTransaction) committed(id string) {
	tx.plug.mu.Lock()
	defer tx.plug.mu.Unlock()
	for _, st := range tx.plug.allInstancesLocked() {
		st.window.name(id)
	}
}

func (tx irrTransaction) rollback(id string) error {
	plug := tx.plug
	plug.mu.Lock()
	for _, st := range plug.allInstancesLocked() {
		st.window.undo(id)
	}
	plug.mu.Unlock()
	err := tx.config.Rollback()
	plug.mu.Lock()
	for _, st := range plug.allInstancesLocked() {
		st.window.undid()
	}
	plug.mu.Unlock()
	return err
}

func parseIRRSections(sections []sdk.ConfigSection) (irrDelivery, bool, error) {
	return parseIRRSectionsWithPrevious(sections, irrDelivery{})
}

func parseIRRSectionsWithPrevious(sections []sdk.ConfigSection, previous irrDelivery) (irrDelivery, bool, error) {
	out := previous.clone()
	found := false
	for _, section := range sections {
		switch section.Root {
		case configRootBGP:
			bgpCfg, ok := configjson.ParseBGPSubtree(section.Data)
			if !ok {
				return irrDelivery{}, false, errFilterIrrInvalidBgpConfigJson
			}
			if _, err := parseIRRDelivery(bgpCfg); err != nil {
				return irrDelivery{}, false, err
			}
			out.bgp = bgpCfg
			found = true
		case instanceRootBGP:
			bgpCfg, present, err := parseInstanceBGPSection(section)
			if err != nil {
				return irrDelivery{}, false, err
			}
			instName := normalizeNetworkInstance(section.NetworkInstance)
			if !present {
				delete(out.instances, instName)
				found = true
				continue
			}
			if _, err := parseIRRDelivery(bgpCfg); err != nil {
				return irrDelivery{}, false, err
			}
			if out.instances == nil {
				out.instances = make(map[string]map[string]any)
			}
			out.instances[instName] = bgpCfg
			found = true
		}
	}
	if !found {
		return irrDelivery{}, false, nil
	}
	if len(out.instances) == 0 {
		out.instances = nil
	}
	return out, true, nil
}

// parseIRRDelivery validates one bgp root for handleConfigure. It refuses any
// peer or group session irr as-set that fails irr.ValidateASSetName
// (exact-or-reject, AC-34), and any import chain entry that names this plugin
// with a filter it does not serve.
func parseIRRDelivery(bgpCfg map[string]any) (irrDelivery, error) { //nolint:unparam // default-instance wrapper matching parseIRRDeliveryInInstance; callers currently inspect only the error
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
