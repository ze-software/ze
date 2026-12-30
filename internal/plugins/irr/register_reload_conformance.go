// Design: docs/architecture/irr-owner.md -- reload conformance fixture for irr plugin

package irr

import (
	"context"
	"encoding/binary"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: irr: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootSystem: map[string]any{
			"irr": map[string]any{
				"server":           "whois.a.example.net",
				"source-address":   "127.0.0.1",
				"refresh-interval": "1800",
			},
		},
	}
	treeB = map[string]any{
		configRootSystem: map[string]any{
			"irr": map[string]any{
				"server":           "whois.b.example.net",
				"source-address":   "127.0.0.2",
				"refresh-interval": "7200",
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

type conformanceResolver struct{}

func newConformanceResolver(_ ownerConfig) resolver {
	return &conformanceResolver{}
}

func (r *conformanceResolver) refresh(_ context.Context, _ string) (*store.CachedEntry, error) {
	return nil, nil //nolint:nilnil // conformance stub returns cache miss without error
}

func (r *conformanceResolver) seed(_ store.CachedEntry) error { return nil }
func (r *conformanceResolver) forget(_ string)                {}
func (r *conformanceResolver) discover(_ context.Context, asn uint32) (string, error) {
	return literalASSet(asn), nil
}
func (r *conformanceResolver) useClients(_ ownerConfig) {}
func (r *conformanceResolver) clearCache(_ rpc.ResolverCacheClearInput) (int, error) {
	return 0, nil
}

type conformanceObserved struct {
	Server          string
	ServerKey       string
	SourceAddress   string
	RefreshInterval uint32
	Schedule        string
}

type conformanceHarness struct {
	cancel     context.CancelFunc
	owner      *owner
	cfgTx      *sdk.ConfigTx[ownerConfig]
	configured bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	st := newConformanceStateIO()
	o := newOwner(st, st, newConformanceResolver)
	cfgTx := sdk.NewConfigTx(defaultOwnerConfig(), parseOwnerConfig, o.configure)

	ctx, cancel := context.WithCancel(context.Background())
	o.start(ctx)

	return &conformanceHarness{
		cancel: cancel,
		owner:  o,
		cfgTx:  cfgTx,
	}, nil
}

func (h *conformanceHarness) Apply(_ context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRootSystem})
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
	ans := h.owner.do(func(reqCtx context.Context) commandAnswer {
		h.owner.absorb(reqCtx)
		h.owner.plan()
		h.owner.publishView()
		return commandAnswer{}
	})
	return ans.err
}

func (h *conformanceHarness) Observe(_ context.Context) (any, error) {
	show, err := h.owner.showIRR()
	if err != nil {
		return nil, err
	}
	var src, serverKey string
	ans := h.owner.do(func(_ context.Context) commandAnswer {
		src = h.owner.cfg.sourceAddress
		serverKey = h.owner.serverKey
		return commandAnswer{}
	})
	if ans.err != nil {
		return nil, ans.err
	}
	return conformanceObserved{
		Server:          show.Server,
		ServerKey:       serverKey,
		SourceAddress:   src,
		RefreshInterval: show.RefreshInterval,
		Schedule:        show.Schedule,
	}, nil
}

func (h *conformanceHarness) Close() error {
	h.cancel()
	h.owner.stopped()
	return nil
}
