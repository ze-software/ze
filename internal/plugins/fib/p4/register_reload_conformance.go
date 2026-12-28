// Design: docs/architecture/fib/README.md -- FIB P4 reload conformance
// Related: register.go -- plugin registration
// Related: fibp4.go -- P4 FIB state machine and show output

package fibp4

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	fibP4PluginName = "fib-p4"
	fibP4ConfigRoot = "fib/p4"
)

func init() {
	if err := registry.RegisterReloadConformance(fibP4PluginName, registry.ReloadConformanceFixture{
		Trees:      reloadConformanceTrees,
		NewHarness: newReloadConformanceHarness,
	}); err != nil {
		panic("BUG: fib-p4: reload conformance registration failed: " + err.Error())
	}
}

func reloadConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"fib": map[string]any{
			"p4": map[string]any{
				"target":        "127.0.0.1:9559",
				"device-id":     "1",
				"flush-on-stop": "false",
			},
		},
	}
	treeB = map[string]any{
		"fib": map[string]any{
			"p4": map[string]any{
				"target":        "127.0.0.1:9560",
				"device-id":     "2",
				"flush-on-stop": "true",
			},
		},
	}
	return treeA, treeB
}

type conformanceP4Config struct {
	Target      string
	DeviceID    uint64
	FlushOnStop bool
}

type conformanceP4Backend struct {
	mu       sync.Mutex
	target   string
	deviceID uint64
	closed   bool
	routes   map[string]string
}

func newConformanceP4Backend(target string, deviceID uint64) *conformanceP4Backend {
	return &conformanceP4Backend{
		target:   target,
		deviceID: deviceID,
		routes:   make(map[string]string),
	}
}

func (b *conformanceP4Backend) addRoute(prefix, nextHop string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.routes[prefix] = nextHop
	return nil
}

func (b *conformanceP4Backend) delRoute(prefix string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.routes, prefix)
	return nil
}

func (b *conformanceP4Backend) replaceRoute(prefix, nextHop string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.routes[prefix] = nextHop
	return nil
}

func (b *conformanceP4Backend) close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	return nil
}

type conformanceP4Route struct {
	Prefix  string `json:"prefix"`
	NextHop string `json:"next-hop"`
}

type reloadConformanceObserved struct {
	Target      string               `json:"target"`
	DeviceID    uint64               `json:"device-id"`
	FlushOnStop bool                 `json:"flush-on-stop"`
	Connected   bool                 `json:"connected"`
	Routes      []conformanceP4Route `json:"routes"`
}

type reloadConformanceHarness struct {
	tx          *sdk.ConfigTx[conformanceP4Config]
	prevTree    map[string]any
	backend     *conformanceP4Backend
	fib         *fibP4
	flushOnStop bool
}

func newReloadConformanceHarness() (registry.ReloadConformanceHarness, error) {
	backend := newConformanceP4Backend("", 0)
	h := &reloadConformanceHarness{
		backend: backend,
		fib:     newFIBP4(backend),
	}
	h.tx = sdk.NewConfigTx(conformanceP4Config{DeviceID: 1}, parseFIBP4ConformanceConfig, h.install)
	return h, nil
}

func parseFIBP4ConformanceConfig(sections []sdk.ConfigSection) (conformanceP4Config, bool, error) {
	for _, sec := range sections {
		if sec.Root != fibP4ConfigRoot {
			continue
		}
		if sec.Data == "" {
			return conformanceP4Config{DeviceID: 1}, true, nil
		}
		var delivered map[string]any
		if err := json.Unmarshal([]byte(sec.Data), &delivered); err != nil {
			return conformanceP4Config{}, false, fmt.Errorf("fib/p4: invalid config JSON: %w", err)
		}
		if len(delivered) == 0 {
			return conformanceP4Config{DeviceID: 1}, true, nil
		}
		sectionMap := configvalue.Section(fibP4ConfigRoot, delivered)
		if sectionMap == nil {
			return conformanceP4Config{}, false, fmt.Errorf("fib/p4: config section carries no %q object", fibP4ConfigRoot)
		}
		cfg := conformanceP4Config{DeviceID: 1}
		if target, ok := sectionMap["target"].(string); ok {
			cfg.Target = target
		}
		if devID, ok := configvalue.Int(sectionMap["device-id"]); ok && devID >= 0 {
			cfg.DeviceID = uint64(devID)
		}
		if flush, ok := configvalue.Bool(sectionMap["flush-on-stop"]); ok {
			cfg.FlushOnStop = flush
		}
		return cfg, true, nil
	}
	return conformanceP4Config{}, false, nil
}

func (h *reloadConformanceHarness) install(cfg conformanceP4Config) error {
	if h.backend == nil || h.backend.target != cfg.Target || h.backend.deviceID != cfg.DeviceID {
		if h.backend != nil {
			_ = h.backend.close() //nolint:errcheck // closing old fake backend during rebind
		}
		h.backend = newConformanceP4Backend(cfg.Target, cfg.DeviceID)
		h.fib = newFIBP4(h.backend)
	}
	h.flushOnStop = cfg.FlushOnStop
	return nil
}

func (h *reloadConformanceHarness) Apply(_ context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, []string{fibP4ConfigRoot}, nil)
	if err != nil {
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
	h.backend.mu.Lock()
	target := h.backend.target
	deviceID := h.backend.deviceID
	connected := !h.backend.closed
	routes := make([]conformanceP4Route, 0, len(h.backend.routes))
	for prefix, nextHop := range h.backend.routes {
		routes = append(routes, conformanceP4Route{Prefix: prefix, NextHop: nextHop})
	}
	h.backend.mu.Unlock()

	slices.SortFunc(routes, func(a, b conformanceP4Route) int {
		return cmp.Compare(a.Prefix, b.Prefix)
	})

	return reloadConformanceObserved{
		Target:      target,
		DeviceID:    deviceID,
		FlushOnStop: h.flushOnStop,
		Connected:   connected,
		Routes:      routes,
	}, nil
}

func (h *reloadConformanceHarness) Close() error {
	if h.fib != nil {
		h.fib.stop(h.flushOnStop)
	}
	if h.backend != nil {
		return h.backend.close()
	}
	return nil
}
