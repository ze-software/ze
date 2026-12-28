// Design: docs/architecture/container/runtime.md -- reload conformance fixture for container plugin

package container

import (
	"context"
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: container: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRoot: map[string]any{
			containerShell: map[string]any{
				leafIdleTimeout:     "600",
				leafAbsoluteTimeout: "3600",
				leafSessionLimit:    "2",
			},
			listInstance: map[string]any{
				"app-a": map[string]any{
					leafEnabled: "false",
					leafImage:   "docker.io/library/alpine:3.20",
					leafMemory:  "256",
					leafCPU:     "100",
					leafStorage: "256",
				},
			},
		},
	}
	treeB = map[string]any{
		configRoot: map[string]any{
			containerShell: map[string]any{
				leafIdleTimeout:     "900",
				leafAbsoluteTimeout: "7200",
				leafSessionLimit:    "4",
			},
			listInstance: map[string]any{
				"app-b": map[string]any{
					leafEnabled: "false",
					leafImage:   "docker.io/library/busybox:1.36",
					leafMemory:  "512",
					leafCPU:     "100",
					leafStorage: "512",
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceInstanceObserved struct {
	Name       string
	State      State
	Image      string
	MemoryMiB  uint32
	StorageMiB uint32
}

type conformanceObserved struct {
	ShellIdleSeconds     int64
	ShellAbsoluteSeconds int64
	ShellSessionLimit    int
	Instances            []conformanceInstanceObserved
}

type conformanceHarness struct {
	cancel     context.CancelFunc
	sup        *supervisor
	inst       *configInstaller
	tx         *sdk.ConfigTx[containerConfig]
	configured bool
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	ctx, cancel := context.WithCancel(context.Background())
	sup := newSupervisor(slogutil.DiscardLogger(), nil, nil, nil)
	inst := newConfigInstaller(ctx, sup, nil)
	tx := sdk.NewConfigTx(containerConfig{}, parseContainerSectionsWithPrivilege, inst.install)
	return &conformanceHarness{
		cancel: cancel,
		sup:    sup,
		inst:   inst,
		tx:     tx,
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
	facts := stateViewOf(h.sup)
	if len(facts) == 0 {
		return nil, errors.New("container: no configured container instances")
	}

	h.sup.mu.Lock()
	shellCfg := h.sup.shell
	instances := make([]conformanceInstanceObserved, 0, len(facts))
	for i := range facts {
		f := &facts[i]
		des := h.sup.desired[f.Name]
		instances = append(instances, conformanceInstanceObserved{
			Name:       f.Name,
			State:      f.State,
			Image:      des.image,
			MemoryMiB:  des.memoryMiB,
			StorageMiB: des.storageMiB,
		})
	}
	h.sup.mu.Unlock()

	slices.SortFunc(instances, func(a, b conformanceInstanceObserved) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})

	return conformanceObserved{
		ShellIdleSeconds:     int64(shellCfg.idleTimeout.Seconds()),
		ShellAbsoluteSeconds: int64(shellCfg.absoluteTimeout.Seconds()),
		ShellSessionLimit:    shellCfg.sessionLimit,
		Instances:            instances,
	}, nil
}

func (h *conformanceHarness) Close() error {
	h.sup.close()
	h.cancel()
	return nil
}
