// Design: docs/architecture/plugin/plugin-system.md -- registration fields, the seal after start-up
// Related: registry.go -- Registration, Snapshot, Restore, Reset
// Related: seal.go -- Seal, refuseSealedLocked

package registry

import (
	"context"
	"errors"
	"fmt"
	"maps"
)

// ErrReloadConformancePrerequisite indicates that a host OS or kernel
// capability required to execute a reload conformance fixture (for example
// Linux SO_PEERPIDFD and pidfs for VPP sockets) is absent on the current host.
var ErrReloadConformancePrerequisite = errors.New("reload conformance host prerequisite unavailable")

// ReloadConformanceHarness drives a single plugin instance through initial
// apply, config change apply, rollback, and state observation for
// registration-driven reload conformance.
type ReloadConformanceHarness interface {
	Apply(ctx context.Context, tree map[string]any) error
	Observe(ctx context.Context) (any, error)
	Close() error
}

// ReloadConformanceFixture declares two distinct candidate config trees and a
// fresh harness constructor for a plugin owning ConfigRoots.
type ReloadConformanceFixture struct {
	Trees      func() (treeA, treeB map[string]any)
	NewHarness func() (ReloadConformanceHarness, error)
}

// reloadConformances stores fixtures registered through
// RegisterReloadConformance outside Registration structs, guarded by mu and
// sealed.
var reloadConformances = make(map[string]ReloadConformanceFixture)

// RegisterReloadConformance registers the reload conformance fixture for a
// compiled-in plugin during init(), before Seal.
func RegisterReloadConformance(pluginName string, fixture ReloadConformanceFixture) error {
	mu.Lock()
	defer mu.Unlock()

	if err := refuseSealedLocked("reload conformance", pluginName); err != nil {
		return err
	}
	if pluginName == "" {
		return ErrEmptyName
	}
	if fixture.Trees == nil {
		return fmt.Errorf("registry: reload conformance %q requires non-nil Trees", pluginName)
	}
	if fixture.NewHarness == nil {
		return fmt.Errorf("registry: reload conformance %q requires non-nil NewHarness", pluginName)
	}
	if _, exists := reloadConformances[pluginName]; exists {
		return fmt.Errorf("registry: duplicate reload conformance registration for %q", pluginName)
	}
	reloadConformances[pluginName] = fixture
	return nil
}

// ReloadConformanceFor returns the reload conformance fixture registered for
// pluginName, preferring an inline Registration.ReloadConformance when present.
func ReloadConformanceFor(pluginName string) (ReloadConformanceFixture, bool) {
	mu.RLock()
	defer mu.RUnlock()

	if reg, ok := plugins[pluginName]; ok && reg.ReloadConformance != nil {
		return *reg.ReloadConformance, true
	}
	fix, ok := reloadConformances[pluginName]
	return fix, ok
}

func cloneReloadConformances(src map[string]ReloadConformanceFixture) map[string]ReloadConformanceFixture {
	dst := make(map[string]ReloadConformanceFixture, len(src))
	maps.Copy(dst, src)
	return dst
}
