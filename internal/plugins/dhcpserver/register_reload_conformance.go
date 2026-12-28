// Design: docs/architecture/provisioning/dhcp-server.md -- reload conformance fixture for dhcpserver plugin

package dhcpserver

import (
	"context"
	"errors"
	"net"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	if err := registry.RegisterReloadConformance("dhcpserver", registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: dhcpserver: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootService: map[string]any{
			"dhcp-server": map[string]any{
				"enabled":          "true",
				"listen-interface": []string{"eth0"},
				"shared-network": map[string]any{
					"LAN": map[string]any{
						"subnet": map[string]any{
							"10.0.1.0/24": map[string]any{
								"range": map[string]any{
									"start": "10.0.1.100",
									"stop":  "10.0.1.200",
								},
								"lease-time":     "3600",
								"default-router": "10.0.1.1",
							},
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootService: map[string]any{
			"dhcp-server": map[string]any{
				"enabled":          "true",
				"listen-interface": []string{"eth1"},
				"shared-network": map[string]any{
					"LAN": map[string]any{
						"subnet": map[string]any{
							"10.0.2.0/24": map[string]any{
								"range": map[string]any{
									"start": "10.0.2.50",
									"stop":  "10.0.2.150",
								},
								"lease-time":     "7200",
								"default-router": "10.0.2.1",
							},
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceSubnetObserved struct {
	Network       string
	Prefix        string
	Ranges        []string
	LeaseTimeSec  uint32
	DefaultRouter string
}

type conformanceObserved struct {
	Enabled          bool
	ListenInterfaces []string
	Subnets          []conformanceSubnetObserved
}

type conformanceHarness struct {
	srv         *dhcpServer
	tx          *sdk.ConfigTx[serverConfig]
	origListen  func(string) (*net.UDPConn, error)
	origResolve func(string) (string, error)
	configured  bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	origListen := dhcpListen
	origResolve := dhcpResolveDevice
	dhcpResolveDevice = func(name string) (string, error) {
		return name, nil
	}
	dhcpListen = func(_ string) (*net.UDPConn, error) {
		return net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	}

	srv := &dhcpServer{log: slogutil.DiscardLogger()}
	tx := sdk.NewConfigTx(serverConfig{}, parseDHCPSections, srv.install)
	return &conformanceHarness{
		srv:         srv,
		tx:          tx,
		origListen:  origListen,
		origResolve: origResolve,
	}, nil
}

func (h *conformanceHarness) Apply(_ context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRootService})
	if err != nil {
		return err
	}
	if !h.configured {
		if err := h.srv.configureAtBoot(h.tx, sections); err != nil {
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
	if len(h.srv.handlers) == 0 {
		return nil, errors.New("dhcpserver: no active handlers")
	}
	if len(h.srv.listeners) == 0 {
		return nil, errors.New("dhcpserver: no active listeners")
	}
	ifaces := make([]string, len(h.srv.listeners))
	for i, ln := range h.srv.listeners {
		ifaces[i] = ln.iface
	}
	slices.Sort(ifaces)

	subnets := make([]conformanceSubnetObserved, 0, len(h.srv.handlers))
	for _, handler := range h.srv.handlers {
		ranges := make([]string, 0, len(handler.subnet.Ranges))
		for _, r := range handler.subnet.Ranges {
			ranges = append(ranges, r.Start.String()+"-"+r.Stop.String())
		}
		slices.Sort(ranges)
		router := ""
		if handler.subnet.DefaultRouter.IsValid() {
			router = handler.subnet.DefaultRouter.String()
		}
		subnets = append(subnets, conformanceSubnetObserved{
			Network:       handler.network,
			Prefix:        handler.subnet.Prefix.String(),
			Ranges:        ranges,
			LeaseTimeSec:  handler.subnet.LeaseTimeSec,
			DefaultRouter: router,
		})
	}
	slices.SortFunc(subnets, func(a, b conformanceSubnetObserved) int {
		if a.Network != b.Network {
			if a.Network < b.Network {
				return -1
			}
			return 1
		}
		if a.Prefix < b.Prefix {
			return -1
		}
		if a.Prefix > b.Prefix {
			return 1
		}
		return 0
	})

	return conformanceObserved{
		Enabled:          h.srv.running.Enabled,
		ListenInterfaces: ifaces,
		Subnets:          subnets,
	}, nil
}

func (h *conformanceHarness) Close() error {
	h.srv.stop()
	dhcpListen = h.origListen
	dhcpResolveDevice = h.origResolve
	return nil
}
