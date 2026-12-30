// Design: docs/architecture/dns/lan-resolver.md -- reload conformance fixture for dnsresolver plugin

package dnsresolver

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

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
		panic("BUG: dnsresolver: reload conformance registration failed: " + err.Error())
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
	return 15353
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
			"dns-resolver": map[string]any{
				"enabled": "true",
				"listener": map[string]any{
					"lan": map[string]any{
						"ip":       "127.0.0.1",
						cfgKeyPort: strconv.Itoa(int(portA)),
					},
				},
				"allow-from": []string{"127.0.0.0/8"},
				cfgKeyForward: map[string]any{
					"server": map[string]any{
						"192.0.2.1": map[string]any{
							"source-address": "auto",
						},
					},
					"server-order": []string{"192.0.2.1"},
				},
				cfgKeyCache: map[string]any{
					"size":             "1024",
					"max-ttl":          "3600",
					"max-negative-ttl": "300",
				},
				"limit": map[string]any{
					"outstanding":     "512",
					"per-client-rate": "100",
				},
			},
		},
	}
	treeB = map[string]any{
		configRootService: map[string]any{
			"dns-resolver": map[string]any{
				"enabled": "true",
				"listener": map[string]any{
					"lan": map[string]any{
						"ip":       "127.0.0.1",
						cfgKeyPort: strconv.Itoa(int(portB)),
					},
				},
				"allow-from": []string{"10.0.0.0/8", "127.0.0.0/8"},
				cfgKeyForward: map[string]any{
					"server": map[string]any{
						"198.51.100.1": map[string]any{
							"source-address": "auto",
						},
					},
					"server-order": []string{"198.51.100.1"},
				},
				cfgKeyCache: map[string]any{
					"size":             "2048",
					"max-ttl":          "7200",
					"max-negative-ttl": "600",
				},
				"limit": map[string]any{
					"outstanding":     "1024",
					"per-client-rate": "200",
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceListenerObserved struct {
	Name string
	Addr string
	UDP  string
	TCP  string
}

type conformanceObserved struct {
	Enabled        bool
	AllowCount     int
	Upstreams      []string
	Outstanding    uint32
	PerClientRate  uint32
	MaxTTL         uint32
	MaxNegativeTTL uint32
	CacheSize      int
	Listeners      []conformanceListenerObserved
}

type conformanceHarness struct {
	res        *resolver
	inst       *resolverInstaller
	tx         *sdk.ConfigTx[resolverConfig]
	configured bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	log := slogutil.DiscardLogger()
	res := newResolver(time.Now)
	res.start()
	srv := newResolverServer(log, res)
	inst := &resolverInstaller{srv: srv, res: res, log: log}
	tx := sdk.NewConfigTx(defaultConfig(), parseResolverSections, inst.install)
	return &conformanceHarness{
		res:  res,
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
	cfg, present, err := parseResolverSections(sections)
	if err != nil {
		return err
	}
	if present {
		if srcErr := firstSourceErr(cfg); srcErr != nil {
			return srcErr
		}
	}
	if err := h.tx.Verify(sections); err != nil {
		return err
	}
	return h.tx.Apply()
}

func (h *conformanceHarness) Observe(_ context.Context) (any, error) {
	pol := h.res.policy.Load()
	if pol == nil {
		return nil, errors.New("dnsresolver: no published policy")
	}
	cfg := h.res.shown.Load()
	upstreams := make([]string, 0, len(pol.forward))
	for _, u := range pol.forward {
		upstreams = append(upstreams, u.addrPort().String())
	}
	slices.Sort(upstreams)

	listeners := make([]conformanceListenerObserved, 0, len(cfg.Listeners))
	for _, l := range cfg.Listeners {
		ap := netip.AddrPortFrom(l.IP, l.Port)
		stateMap := h.res.listeners.show(ap)
		udpState, _ := stateMap["udp"].(string)
		tcpState, _ := stateMap["tcp"].(string)
		listeners = append(listeners, conformanceListenerObserved{
			Name: l.Name,
			Addr: ap.String(),
			UDP:  udpState,
			TCP:  tcpState,
		})
	}
	slices.SortFunc(listeners, func(a, b conformanceListenerObserved) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})

	return conformanceObserved{
		Enabled:        cfg.Enabled,
		AllowCount:     cfg.Access.allowCount,
		Upstreams:      upstreams,
		Outstanding:    pol.outstanding,
		PerClientRate:  pol.clientRate,
		MaxTTL:         pol.maxTTL,
		MaxNegativeTTL: pol.maxNegTTL,
		CacheSize:      int(cfg.CacheSize),
		Listeners:      listeners,
	}, nil
}

func (h *conformanceHarness) Close() error {
	h.inst.srv.stop()
	h.res.stop()
	return nil
}
