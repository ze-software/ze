// Design: docs/architecture/dns/geodns.md -- reload conformance fixture for geodns plugin

package geodns

import (
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"sync"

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
		panic("BUG: geodns: reload conformance registration failed: " + err.Error())
	}
}

var (
	conformancePortsOnce sync.Once
	conformancePortA     uint16
	conformancePortB     uint16
)

func allocConformanceLoopbackPort() uint16 {
	var lc net.ListenConfig
	ctx := context.Background()
	for range 20 {
		tcp, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			continue
		}
		addr, ok := tcp.Addr().(*net.TCPAddr)
		if !ok {
			_ = tcp.Close() //nolint:errcheck // probe socket cleanup
			continue
		}
		udp, err := lc.ListenPacket(ctx, "udp", addr.String())
		_ = tcp.Close() //nolint:errcheck // probe socket cleanup
		if err != nil {
			continue
		}
		_ = udp.Close() //nolint:errcheck // probe socket cleanup
		return uint16(addr.Port)
	}
	return 15300
}

func conformancePorts() (uint16, uint16) {
	conformancePortsOnce.Do(func() {
		conformancePortA = allocConformanceLoopbackPort()
		conformancePortB = allocConformanceLoopbackPort()
		if conformancePortB == conformancePortA {
			conformancePortB = allocConformanceLoopbackPort()
		}
	})
	return conformancePortA, conformancePortB
}

func conformanceTrees() (treeA, treeB map[string]any) {
	portA, portB := conformancePorts()
	treeA = map[string]any{
		configRootService: map[string]any{
			"geodns": map[string]any{
				cfgKeyEnabled: "true",
				cfgKeyZone:    []string{"a.example."},
				"nameserver":  []string{loopbackIPv4},
				"listener": map[string]any{
					"main": map[string]any{
						"ip":       loopbackIPv4,
						cfgKeyPort: strconv.Itoa(int(portA)),
					},
				},
				"soa": map[string]any{
					"serial-mode": "fixed",
					cfgKeySerial:  "100",
				},
				sourceFieldHostSet: map[string]any{
					"set-a": map[string]any{
						"host": map[string]any{
							"www.a.example.": map[string]any{
								cfgKeyAddress: []string{"192.0.2.10"},
							},
						},
					},
				},
				"source": map[string]any{
					"0.0.0.0/0": map[string]any{
						sourceFieldHostSet: "set-a",
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootService: map[string]any{
			"geodns": map[string]any{
				cfgKeyEnabled: "true",
				cfgKeyZone:    []string{"b.example."},
				"nameserver":  []string{loopbackIPv4},
				"listener": map[string]any{
					"main": map[string]any{
						"ip":       loopbackIPv4,
						cfgKeyPort: strconv.Itoa(int(portB)),
					},
				},
				"soa": map[string]any{
					"serial-mode": "fixed",
					cfgKeySerial:  "200",
				},
				sourceFieldHostSet: map[string]any{
					"set-b": map[string]any{
						"host": map[string]any{
							"www.b.example.": map[string]any{
								cfgKeyAddress: []string{"198.51.100.20"},
							},
						},
					},
				},
				"source": map[string]any{
					"0.0.0.0/0": map[string]any{
						sourceFieldHostSet: "set-b",
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceObserved struct {
	Enabled        bool
	Listeners      []string
	Zones          []string
	ClientIPSource string
	Serial         uint32
	Sources        []string
	Names          []string
}

type conformanceHarness struct {
	inst       *geodnsInstaller
	tx         *sdk.ConfigTx[geodnsConfig]
	configured bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	log := slogutil.DiscardLogger()
	mgr := newServerManager(log)
	inst := &geodnsInstaller{mgr: mgr, log: log}
	tx := sdk.NewConfigTx(defaultConfig(), parseGeoDNSSections, inst.install)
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
		return nil, errors.New("geodns: no published state snapshot")
	}
	listeners := make([]string, len(st.cfg.Listeners))
	for i, l := range st.cfg.Listeners {
		listeners[i] = net.JoinHostPort(l.IP.String(), strconv.Itoa(int(l.Port)))
	}
	slices.Sort(listeners)

	zones := slices.Clone(st.cfg.Zones)
	slices.Sort(zones)

	sources := make([]string, len(st.cfg.Sources))
	for i, s := range st.cfg.Sources {
		sources[i] = s.Prefix.String() + "->" + s.HostSet
	}
	slices.Sort(sources)

	names := make([]string, 0, len(st.names))
	for n := range st.names {
		names = append(names, n)
	}
	slices.Sort(names)

	return conformanceObserved{
		Enabled:        st.cfg.Enabled,
		Listeners:      listeners,
		Zones:          zones,
		ClientIPSource: st.cfg.ClientIPSource,
		Serial:         st.serial,
		Sources:        sources,
		Names:          names,
	}, nil
}

func (h *conformanceHarness) Close() error {
	h.inst.mgr.stopAll()
	storeState(nil)
	return nil
}
