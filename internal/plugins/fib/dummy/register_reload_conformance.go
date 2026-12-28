// Design: docs/architecture/fib/README.md -- FIB dummy reload conformance
// Related: register.go -- plugin registration and config parser
// Related: fibdummy.go -- in-memory route table

package fibdummy

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      reloadConformanceTrees,
		NewHarness: newReloadConformanceHarness,
	}); err != nil {
		panic("BUG: fib-dummy: reload conformance registration failed: " + err.Error())
	}
}

func reloadConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"fib": map[string]any{
			"dummy": map[string]any{},
		},
	}
	treeB = map[string]any{
		"fib": map[string]any{},
	}
	return treeA, treeB
}

type reloadConformanceObserved struct {
	Active     bool       `json:"active"`
	Forwarding string     `json:"forwarding"`
	Routes     []routeRow `json:"routes"`
}

type reloadConformanceHarness struct {
	fib      *dummyFIB
	tx       *sdk.ConfigTx[bool]
	prevTree map[string]any
	active   bool
}

func newReloadConformanceHarness() (registry.ReloadConformanceHarness, error) {
	h := &reloadConformanceHarness{
		fib: newDummyFIB(time.Time{}),
	}
	h.tx = sdk.NewConfigTx(false, parseFIBDummyActive, h.install)
	return h, nil
}

func parseFIBDummyActive(sections []sdk.ConfigSection) (bool, bool, error) {
	if err := parseFIBDummyConfig(sections); err != nil {
		return false, false, err
	}
	for _, sec := range sections {
		if sec.Root != configRoot {
			continue
		}
		if sec.Data == "" {
			continue
		}
		var delivered map[string]any
		if err := json.Unmarshal([]byte(sec.Data), &delivered); err != nil {
			return false, false, fmt.Errorf("fib/dummy: invalid config JSON: %w", err)
		}
		if len(delivered) == 0 {
			return false, true, nil
		}
		if configvalue.Section(configRoot, delivered) != nil {
			return true, true, nil
		}
	}
	return false, false, nil
}

func (h *reloadConformanceHarness) install(active bool) error {
	h.active = active
	return nil
}

func (h *reloadConformanceHarness) Apply(_ context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, []string{configRoot}, nil)
	if err != nil {
		return err
	}
	if err := verifyFIBDummyConfig(sections); err != nil {
		return err
	}
	if err := h.tx.Verify(sections); err != nil {
		return err
	}
	if err := h.tx.Apply(); err != nil {
		_ = h.tx.Rollback() //nolint:errcheck // best-effort rollback when apply fails
		return err
	}
	h.prevTree = tree
	return nil
}

func (h *reloadConformanceHarness) Observe(_ context.Context) (any, error) {
	return reloadConformanceObserved{
		Active:     h.active,
		Forwarding: forwardingNone,
		Routes:     h.fib.routeRows(),
	}, nil
}

func (h *reloadConformanceHarness) Close() error {
	h.active = false
	return nil
}
