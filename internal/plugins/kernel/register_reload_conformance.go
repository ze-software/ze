// Design: docs/architecture/rib/unified-locrib.md -- kernel route observer reload conformance
// Related: register.go -- plugin registration and table config parser
// Related: kernel.go -- routeObserver and per-table follow state

package kernel

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/routewatch"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      reloadConformanceTrees,
		NewHarness: newReloadConformanceHarness,
	}); err != nil {
		panic("BUG: kernel: reload conformance registration failed: " + err.Error())
	}
}

func reloadConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"kernel": map[string]any{},
	}
	treeB = map[string]any{
		"kernel": map[string]any{},
		"network": map[string]any{
			"instance": map[string]any{
				"red": map[string]any{
					"table": "1001",
				},
			},
		},
	}
	return treeA, treeB
}

var errConformanceTableClosed = errors.New("conformance kernel table closed")

type conformanceBus struct {
	mu   sync.Mutex
	subs map[string][]func(any)
}

func newConformanceBus() *conformanceBus {
	return &conformanceBus{subs: make(map[string][]func(any))}
}

func (b *conformanceBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	key := namespace + ":" + eventType
	handlers := slices.Clone(b.subs[key])
	b.mu.Unlock()
	for _, h := range handlers {
		h(payload)
	}
	return len(handlers), nil
}

func (b *conformanceBus) Subscribe(namespace, eventType string, handler func(payload any)) func() {
	if handler == nil {
		return func() {}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key := namespace + ":" + eventType
	b.subs[key] = append(b.subs[key], handler)
	return func() {}
}

var _ ze.EventBus = (*conformanceBus)(nil)

type conformanceMainTable struct {
	queue  chan func(routewatch.TableHandler) error
	closed chan struct{}
	once   sync.Once
}

func newConformanceMainTable() *conformanceMainTable {
	return &conformanceMainTable{
		queue:  make(chan func(routewatch.TableHandler) error, 64),
		closed: make(chan struct{}),
	}
}

func (t *conformanceMainTable) AwaitLinkChanges() error { return nil }

func (t *conformanceMainTable) ReadRoutes(bool, int) error {
	select {
	case <-t.closed:
		return errConformanceTableClosed
	case t.queue <- func(h routewatch.TableHandler) error {
		h.ReadEnded(false, nil)
		return nil
	}:
		return nil
	}
}

func (t *conformanceMainTable) Receive(wait time.Duration, h routewatch.TableHandler) error {
	var expired <-chan time.Time
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case <-t.closed:
		return errConformanceTableClosed
	case msg := <-t.queue:
		return msg(h)
	case <-expired:
		return routewatch.ErrNoMessage
	}
}

func (t *conformanceMainTable) Close() {
	t.once.Do(func() { close(t.closed) })
}

type reloadConformanceObserved struct {
	ConfiguredTables []uint32 `json:"configured-tables"`
	FollowerTables   []uint32 `json:"follower-tables"`
}

type reloadConformanceHarness struct {
	obs      *routeObserver
	tx       *sdk.ConfigTx[[]uint32]
	prevTree map[string]any
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

func newReloadConformanceHarness() (registry.ReloadConformanceHarness, error) {
	obs := newRouteObserver(newConformanceBus())
	obs.open = func() (mainTable, error) {
		return newConformanceMainTable(), nil
	}
	obs.openTableByID = func(uint32) (mainTable, error) {
		return newConformanceMainTable(), nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	h := &reloadConformanceHarness{
		obs:    obs,
		tx:     sdk.NewConfigTx([]uint32{networkinstance.DefaultTableID}, parseKernelTables, obs.applyConfiguredTables),
		cancel: cancel,
	}
	h.wg.Go(func() {
		obs.run(ctx)
	})
	return h, nil
}

func (h *reloadConformanceHarness) Apply(_ context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, []string{pluginName, networkinstance.ConfigRoot}, nil)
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
	h.obs.mu.Lock()
	configured := slices.Sorted(maps.Keys(h.obs.configuredTables))
	followers := slices.Sorted(maps.Keys(h.obs.tableFollowers))
	h.obs.mu.Unlock()

	return reloadConformanceObserved{
		ConfiguredTables: configured,
		FollowerTables:   followers,
	}, nil
}

func (h *reloadConformanceHarness) Close() error {
	h.cancel()
	h.wg.Wait()
	return nil
}
