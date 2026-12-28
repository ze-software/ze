// Design: docs/architecture/mrt.md -- reload conformance fixture for mrt plugin

package mrt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	if err := registry.RegisterReloadConformance("mrt", registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: mrt: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	base := filepath.Join(os.TempDir(), "ze-mrt-conformance")
	treeA = map[string]any{
		configRoot: map[string]any{
			"extended-timestamp": "true",
			"direction":          "received",
			"peer-filter":        []string{"192.0.2.0/24"},
			"updates": map[string]any{
				"file":     filepath.Join(base, "updates-a.mrt"),
				"interval": "60",
			},
		},
	}
	treeB = map[string]any{
		configRoot: map[string]any{
			"extended-timestamp": "false",
			"direction":          "sent",
			"peer-filter":        []string{"198.51.100.0/24"},
			"all": map[string]any{
				"file":     filepath.Join(base, "all-b.mrt"),
				"interval": "120",
			},
		},
	}
	return treeA, treeB
}

type conformanceObserved struct {
	ExtendedTimestamp bool
	FilterDir         int8
	PeerFilterSet     bool
	PeerPrefixes      []string
	HasUpdates        bool
	HasAll            bool
	HasRoutes         bool
	UpdatesPath       string
	UpdatesIntervalMs int64
	AllPath           string
	AllIntervalMs     int64
}

type conformanceHarness struct {
	rt         *mrtRuntime
	tx         *sdk.ConfigTx[Config]
	configured bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	if prev := activeComp.Swap(nil); prev != nil {
		prev.Stop()
	}
	rt := &mrtRuntime{
		log:      slogutil.DiscardLogger(),
		active:   &activeComp,
		eventBus: getEventBus,
	}
	tx := newMRTConfigTx(rt)
	return &conformanceHarness{
		rt: rt,
		tx: tx,
	}, nil
}

func (h *conformanceHarness) Apply(_ context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot})
	if err != nil {
		return err
	}
	if !h.configured {
		if err := h.tx.Configure(sections); err != nil {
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
	comp := activeComp.Load()
	if comp == nil {
		return nil, errors.New("mrt: no active component")
	}
	prefixes := make([]string, 0, len(comp.peerFilterPrefixes))
	for _, p := range comp.peerFilterPrefixes {
		prefixes = append(prefixes, p.String())
	}
	slices.Sort(prefixes)

	return conformanceObserved{
		ExtendedTimestamp: comp.config.ExtendedTimestamp,
		FilterDir:         comp.filterDir,
		PeerFilterSet:     comp.peerFilterSet,
		PeerPrefixes:      prefixes,
		HasUpdates:        comp.updates != nil,
		HasAll:            comp.allMsgs != nil,
		HasRoutes:         comp.routes != nil,
		UpdatesPath:       comp.config.UpdatesPath,
		UpdatesIntervalMs: comp.config.UpdatesInterval.Milliseconds(),
		AllPath:           comp.config.AllPath,
		AllIntervalMs:     comp.config.AllInterval.Milliseconds(),
	}, nil
}

func (h *conformanceHarness) Close() error {
	if comp := activeComp.Swap(nil); comp != nil {
		comp.Stop()
	}
	return nil
}
