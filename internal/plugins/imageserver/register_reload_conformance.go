// Design: docs/architecture/provisioning/image-server.md -- reload conformance fixture for imageserver plugin

package imageserver

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	if err := registry.RegisterReloadConformance("imageserver", registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: imageserver: reload conformance registration failed: " + err.Error())
	}
}

const imageConfigBoolTrue = "true"

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootService: map[string]any{
			"image-server": map[string]any{
				"enabled":          imageConfigBoolTrue,
				"listen-interface": []string{"eth0"},
				"listen-port":      "8080",
				"image-directory":  "/srv/images-a",
				"reformat":         "refuse",
			},
		},
	}
	treeB = map[string]any{
		configRootService: map[string]any{
			"image-server": map[string]any{
				"enabled":          imageConfigBoolTrue,
				"listen-interface": []string{"eth1"},
				"listen-port":      "8081",
				"image-directory":  "/srv/images-b",
				"reformat":         "ask",
			},
		},
	}
	return treeA, treeB
}

type conformanceObserved struct {
	Enabled          bool
	ListenInterfaces []string
	ListenPort       int
	ImageDirectory   string
	Reformat         string
	BoundTargets     []string
}

type conformanceHarness struct {
	srv         *imageServer
	tx          *sdk.ConfigTx[imageConfig]
	origResolve func(string) (string, error)
	origServe   func(imageConfig, string, listenTarget, *sourceaccess.Counters) (*http.Server, *sourceaccess.Listener, error)
	configured  bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	origResolve := imageResolveIPv4
	origServe := imageServeTarget
	imageResolveIPv4 = func(_ string) (string, error) {
		return "127.0.0.1", nil
	}
	imageServeTarget = func(cfg imageConfig, zefsPath string, target listenTarget, counts *sourceaccess.Counters) (*http.Server, *sourceaccess.Listener, error) {
		// Bind an ephemeral loopback port (:0) instead of cfg.ListenPort.
		ephemeralCfg := cfg
		ephemeralCfg.ListenPort = 0
		return serveTarget(ephemeralCfg, zefsPath, target, counts)
	}

	srv := &imageServer{
		log:            slogutil.DiscardLogger(),
		accessCounters: sourceaccess.Counters{Report: countSourceRefusal},
	}
	tx := sdk.NewConfigTx(imageConfig{}, parseImageSections, srv.install)
	return &conformanceHarness{
		srv:         srv,
		tx:          tx,
		origResolve: origResolve,
		origServe:   origServe,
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
	if len(h.srv.httpServers) == 0 {
		return nil, errors.New("imageserver: no bound HTTP listeners")
	}
	targets := make([]string, 0, len(h.srv.httpServers))
	for _, s := range h.srv.httpServers {
		if s.Addr == "" {
			return nil, errors.New("imageserver: listener has empty bound address")
		}
		targets = append(targets, s.target.iface+"="+s.target.ip)
	}
	slices.Sort(targets)

	ifaces := slices.Clone(h.srv.running.ListenInterfaces)
	slices.Sort(ifaces)

	return conformanceObserved{
		Enabled:          h.srv.running.Enabled,
		ListenInterfaces: ifaces,
		ListenPort:       h.srv.running.ListenPort,
		ImageDirectory:   h.srv.running.ImageDirectory,
		Reformat:         h.srv.running.Reformat,
		BoundTargets:     targets,
	}, nil
}

func (h *conformanceHarness) Close() error {
	h.srv.stop()
	imageResolveIPv4 = h.origResolve
	imageServeTarget = h.origServe
	return nil
}
