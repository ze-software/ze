// Design: docs/architecture/provisioning/tftp-server.md -- reload conformance fixture for tftpserver plugin

package tftpserver

import (
	"context"
	"errors"
	"net"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	if err := registry.RegisterReloadConformance("tftpserver", registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: tftpserver: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootService: map[string]any{
			"tftp-server": map[string]any{
				"enabled":          tftpBoolTrue,
				"listen-interface": []string{"eth0"},
				"root-directory":   "/srv/tftp-a",
				"max-transfers":    "4",
				"timeout":          "5",
				"max-windowsize":   "16",
			},
		},
	}
	treeB = map[string]any{
		configRootService: map[string]any{
			"tftp-server": map[string]any{
				"enabled":          tftpBoolTrue,
				"listen-interface": []string{"eth1"},
				"root-directory":   "/srv/tftp-b",
				"max-transfers":    "8",
				"timeout":          "10",
				"max-windowsize":   "32",
			},
		},
	}
	return treeA, treeB
}

type conformanceObserved struct {
	Enabled          bool
	ListenInterfaces []string
	RootDirectory    string
	MaxTransfers     int
	Timeout          int
	MaxWindowsize    int
	BoundDevices     []string
}

type conformanceHarness struct {
	srv         *tftpServer
	tx          *sdk.ConfigTx[tftpConfig]
	origListen  func(string) (*net.UDPConn, error)
	origBindDev func(string) (string, error)
	configured  bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	origListen := tftpListen
	origBindDev := tftpBindDeviceFor
	tftpBindDeviceFor = func(ifName string) (string, error) {
		return ifName, nil
	}
	tftpListen = func(_ string) (*net.UDPConn, error) {
		return net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	}

	srv := &tftpServer{
		log:      slogutil.DiscardLogger(),
		counters: sourceaccess.Counters{Report: countSourceRefusal},
	}
	tx := sdk.NewConfigTx(tftpConfig{}, parseTFTPSections, srv.install)
	return &conformanceHarness{
		srv:         srv,
		tx:          tx,
		origListen:  origListen,
		origBindDev: origBindDev,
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
	if len(h.srv.listeners) == 0 {
		return nil, errors.New("tftpserver: no bound UDP listeners")
	}
	devices := make([]string, len(h.srv.listeners))
	for i, ln := range h.srv.listeners {
		devices[i] = ln.iface + "=" + ln.device
	}
	slices.Sort(devices)

	ifaces := slices.Clone(h.srv.running.ListenInterfaces)
	slices.Sort(ifaces)

	lim := h.srv.limits.Load()
	if lim == nil {
		return nil, errors.New("tftpserver: missing active transfer limits")
	}

	return conformanceObserved{
		Enabled:          h.srv.running.Enabled,
		ListenInterfaces: ifaces,
		RootDirectory:    h.srv.running.RootDirectory,
		MaxTransfers:     h.srv.running.MaxTransfers,
		Timeout:          int(lim.timeout.Seconds()),
		MaxWindowsize:    lim.windowsizeMax,
		BoundDevices:     devices,
	}, nil
}

func (h *conformanceHarness) Close() error {
	h.srv.stop()
	tftpListen = h.origListen
	tftpBindDeviceFor = h.origBindDev
	return nil
}
