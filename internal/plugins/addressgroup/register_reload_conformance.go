// Design: docs/architecture/address-group-owner.md -- reload conformance fixture for address-group plugin

package addressgroup

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/policygroup"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	if err := registry.RegisterReloadConformance(policygroup.OwnerPlugin, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: addressgroup: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootSystem: map[string]any{
			leafAddressGroup: map[string]any{
				leafRefreshInterval:        "1800",
				leafCountryRefreshInterval: "43200",
				leafRetryInterval:          "30",
			},
		},
	}
	treeB = map[string]any{
		configRootSystem: map[string]any{
			leafAddressGroup: map[string]any{
				leafRefreshInterval:        "7200",
				leafCountryRefreshInterval: "86400",
				leafRetryInterval:          "120",
			},
		},
	}
	return treeA, treeB
}

type conformanceStateIO struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newConformanceStateIO() *conformanceStateIO {
	return &conformanceStateIO{data: make(map[string][]byte)}
}

func (s *conformanceStateIO) StateGet(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, ok := s.data[key]
	if !ok {
		return nil, false, nil
	}
	return slices.Clone(raw), true, nil
}

func (s *conformanceStateIO) StatePut(_ context.Context, key string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = slices.Clone(data)
	return nil
}

func (s *conformanceStateIO) StateRemove(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

func (s *conformanceStateIO) StateList(_ context.Context, prefix string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for k := range s.data {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (s *conformanceStateIO) StateIncrement(_ context.Context, key string) (uint32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cur uint32
	if raw, ok := s.data[key]; ok && len(raw) == 4 {
		cur = binary.BigEndian.Uint32(raw)
	}
	cur++
	s.data[key] = binary.BigEndian.AppendUint32(nil, cur)
	return cur, nil
}

func (s *conformanceStateIO) EmitEvent(_ context.Context, _, _, _, _, _ string) (int, error) {
	return 1, nil
}

type conformanceObserved struct {
	SystemRefreshSec  uint32
	CountryRefreshSec uint32
	SystemRetrySec    uint32
}

type conformanceHarness struct {
	tempDir    string
	cancel     context.CancelFunc
	owner      *owner
	cfgTx      *sdk.ConfigTx[ownerConfig]
	configured bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	tempDir, err := os.MkdirTemp("", "ze-addressgroup-conformance-*")
	if err != nil {
		return nil, err
	}
	st := newConformanceStateIO()
	o := newOwner(st, st, nil, nil, nil)
	o.rirImportDir = tempDir

	cfgTx := sdk.NewConfigTx(defaultOwnerConfig(),
		func(sections []sdk.ConfigSection) (ownerConfig, bool, error) {
			cfg, err := parseOwnerConfig(sections)
			if err != nil {
				return ownerConfig{}, false, err
			}
			return cfg, true, nil
		},
		func(cfg ownerConfig) error {
			o.enqueueConfig(cfg)
			return nil
		},
	)

	workerCtx, cancel := context.WithCancel(context.Background())
	o.start(workerCtx)

	return &conformanceHarness{
		tempDir: tempDir,
		cancel:  cancel,
		owner:   o,
		cfgTx:   cfgTx,
	}, nil
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configPathSystem})
	if err != nil {
		return err
	}
	if !h.configured {
		if err := h.cfgTx.Configure(sections); err != nil {
			return err
		}
		h.configured = true
	} else {
		if err := h.cfgTx.Verify(sections); err != nil {
			return err
		}
		if err := h.cfgTx.Apply(); err != nil {
			return err
		}
	}
	// Barrier on the worker goroutine so pendingConfig is absorbed before Observe.
	ans := h.owner.request(ctx, ownerRequest{
		run: func(reqCtx context.Context) commandAnswer {
			h.owner.absorbPendingConfig(reqCtx)
			h.owner.publishView(reqCtx)
			return commandAnswer{status: statusDone}
		},
	})
	return ans.err
}

func (h *conformanceHarness) Observe(ctx context.Context) (any, error) {
	var obs conformanceObserved
	ans := h.owner.request(ctx, ownerRequest{
		run: func(reqCtx context.Context) commandAnswer {
			h.owner.absorbPendingConfig(reqCtx)
			obs = conformanceObserved{
				SystemRefreshSec:  h.owner.cfg.systemRefresh,
				CountryRefreshSec: h.owner.cfg.countryRefresh,
				SystemRetrySec:    h.owner.cfg.systemRetry,
			}
			return commandAnswer{status: statusDone}
		},
	})
	if ans.err != nil {
		return nil, ans.err
	}
	if obs.SystemRefreshSec == 0 && obs.CountryRefreshSec == 0 && obs.SystemRetrySec == 0 {
		return nil, errors.New("addressgroup: observed zero configuration")
	}
	// Touch time package only if needed? No, uint32 seconds are already exact.
	_ = time.Second
	return obs, nil
}

func (h *conformanceHarness) Close() error {
	h.owner.stop()
	h.cancel()
	return os.RemoveAll(h.tempDir)
}
