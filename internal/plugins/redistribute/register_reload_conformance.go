// Design: docs/architecture/rib/unified-locrib.md -- redistribute orchestrator reload conformance
// Related: register.go -- plugin registration and config lifecycle
// Related: config.go -- ruleState and verifyRedistributeConfig

package redistribute

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/ze"
)

func init() {
	if err := registry.RegisterReloadConformance(Name, registry.ReloadConformanceFixture{
		Trees:      reloadConformanceTrees,
		NewHarness: newReloadConformanceHarness,
	}); err != nil {
		panic("BUG: redistribute-orchestrator: reload conformance registration failed: " + err.Error())
	}
}

func reloadConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRoot: map[string]any{
			destinationLeaf: map[string]any{
				"isis": map[string]any{
					"import": map[string]any{
						"connected": map[string]any{},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRoot: map[string]any{
			destinationLeaf: map[string]any{
				"ospf": map[string]any{
					"import": map[string]any{
						"static": map[string]any{},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type observedRule struct {
	Table       uint32 `json:"table"`
	Destination string `json:"destination"`
	Source      string `json:"source"`
	Final       string `json:"final,omitempty"`
}

type reloadConformanceObserved struct {
	Rules        []observedRule `json:"rules"`
	ActiveTables []uint32       `json:"active-tables"`
}

type reloadConformanceHarness struct {
	rules         *ruleState
	prevTree      map[string]any
	configured    bool
	savedGlobal   *configredist.Evaluator
	savedEventBus *ze.EventBus
	savedReplay   *replayCoordinator
}

func newReloadConformanceHarness() (registry.ReloadConformanceHarness, error) {
	h := &reloadConformanceHarness{
		rules:         &ruleState{},
		savedGlobal:   configredist.Global(),
		savedEventBus: eventBusPtr.Load(),
		savedReplay:   getReplayCoordinator(),
	}
	eventBusPtr.Store(nil)
	setReplayCoordinator(nil)
	return h, nil
}

func (h *reloadConformanceHarness) Apply(_ context.Context, tree map[string]any) error {
	roots := []string{configRoot, instanceRoot, importRoot, instanceImportRoot, policy.RootName, ni.ConfigRoot}
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, roots, nil)
	if err != nil {
		return err
	}
	if err := verifyRedistributeConfig(sections); err != nil {
		return err
	}
	if !h.configured {
		if err := h.rules.configure(sections); err != nil {
			return err
		}
		h.configured = true
		h.prevTree = tree
		return nil
	}
	if err := h.rules.verify(sections); err != nil {
		return err
	}
	if err := h.rules.apply(); err != nil {
		_ = h.rules.rollback() //nolint:errcheck // best-effort rollback when apply fails
		return err
	}
	h.rules.committed()
	h.prevTree = tree
	return nil
}

func (h *reloadConformanceHarness) Observe(_ context.Context) (any, error) {
	ev := configredist.Global()
	var rules []observedRule
	if ev != nil {
		for _, r := range ev.Rules() {
			rules = append(rules, observedRule{
				Table:       r.Table,
				Destination: r.Destination,
				Source:      r.Source,
				Final:       r.Final,
			})
		}
	}
	slices.SortFunc(rules, func(a, b observedRule) int {
		if c := cmp.Compare(a.Table, b.Table); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Destination, b.Destination); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Source, b.Source); c != 0 {
			return c
		}
		return cmp.Compare(a.Final, b.Final)
	})

	h.rules.mu.Lock()
	tables := slices.Sorted(maps.Keys(h.rules.activeTables))
	h.rules.mu.Unlock()

	return reloadConformanceObserved{
		Rules:        rules,
		ActiveTables: tables,
	}, nil
}

func (h *reloadConformanceHarness) Close() error {
	configredist.SetGlobal(h.savedGlobal)
	eventBusPtr.Store(h.savedEventBus)
	setReplayCoordinator(h.savedReplay)
	return nil
}
