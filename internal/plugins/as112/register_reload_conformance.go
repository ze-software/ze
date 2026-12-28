// Design: docs/architecture/dns/as112.md -- reload conformance fixture for as112 plugin

package as112

import (
	"context"
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: as112: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootService: map[string]any{
			"as112": map[string]any{
				"enabled":        "false",
				"address-family": addressFamilyIPv4Only,
				"hostname":       "as112-a.example",
				"facility":       "lon1",
				"location":       "London",
				"asn":            "64512",
				"community":      []string{"64512:100"},
				"watchdog":       "true",
			},
		},
	}
	treeB = map[string]any{
		configRootService: map[string]any{
			"as112": map[string]any{
				"enabled":        "false",
				"address-family": addressFamilyIPv6Only,
				"hostname":       "as112-b.example",
				"facility":       "fra1",
				"location":       "Frankfurt",
				"asn":            "64513",
				"community":      []string{"64513:200"},
				"watchdog":       "false",
			},
		},
	}
	return treeA, treeB
}

type conformanceObserved struct {
	Enabled       bool
	AddressFamily string
	Hostname      string
	Facility      string
	Location      string
	Watchdog      bool
	ASN           uint32
	Communities   []uint32
}

type conformanceHarness struct {
	inst       *as112Installer
	tx         *sdk.ConfigTx[as112Config]
	configured bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	log := slogutil.DiscardLogger()
	prod := newAS112Producer()
	mgr := newServerManager(log, prod.onServingChanged)
	prod.setServingFn(mgr.servingFor)

	inst := newAS112Installer(prod, mgr, log)
	inst.register = func(_, _ string, _ []string) error { return nil }
	inst.unregister = func(string) {}

	tx := sdk.NewConfigTx(defaultConfig(), parseAS112Sections, inst.install)
	return &conformanceHarness{
		inst: inst,
		tx:   tx,
	}, nil
}

func (h *conformanceHarness) Apply(_ context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRootService})
	if err != nil {
		return err
	}
	if !h.configured {
		if err := h.inst.configureAtBoot(h.tx, sections); err != nil {
			return err
		}
		h.configured = true
		return nil
	}
	if err := h.tx.Verify(sections); err != nil {
		return err
	}
	return h.tx.Apply()
}

func (h *conformanceHarness) Observe(_ context.Context) (any, error) {
	st := loadState()
	if st == nil {
		return nil, errors.New("as112: no published state snapshot")
	}
	h.inst.prod.mu.Lock()
	asn := h.inst.prod.lastCfg.ASN
	comms := slices.Clone(h.inst.prod.lastCfg.Community)
	h.inst.prod.mu.Unlock()
	slices.Sort(comms)

	return conformanceObserved{
		Enabled:       st.cfg.Enabled,
		AddressFamily: st.cfg.AddressFamily,
		Hostname:      st.cfg.Hostname,
		Facility:      st.cfg.Facility,
		Location:      st.cfg.Location,
		Watchdog:      st.cfg.Watchdog,
		ASN:           asn,
		Communities:   comms,
	}, nil
}

func (h *conformanceHarness) Close() error {
	h.inst.mgr.stopAll()
	h.inst.prod.withdraw()
	storeState(nil)
	return nil
}
