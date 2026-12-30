// Design: docs/architecture/cli/command-namespacing.md -- network-instance reload conformance
// Related: register.go -- plugin registration and section parser
// Related: cmd_show.go -- instanceView and show network instance rows

package networkinstance

import (
	"context"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      reloadConformanceTrees,
		NewHarness: newReloadConformanceHarness,
	}); err != nil {
		panic("BUG: network-instance: reload conformance registration failed: " + err.Error())
	}
}

const conformanceVRFRed = "red"

func reloadConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		ni.ConfigRoot: map[string]any{
			ni.InstanceListKey: map[string]any{
				conformanceVRFRed: map[string]any{
					ni.TableLeaf: "1001",
				},
			},
		},
	}
	treeB = map[string]any{
		ni.ConfigRoot: map[string]any{
			ni.InstanceListKey: map[string]any{
				conformanceVRFRed: map[string]any{
					ni.TableLeaf: "1001",
				},
				"blue": map[string]any{
					ni.TableLeaf: "1002",
				},
			},
		},
	}
	return treeA, treeB
}

// conformanceHostLinks is a fixed fake kernel link table so show network instance
// resolves active instances and members deterministically on both Darwin and Linux
// without touching real netlink sockets.
var conformanceHostLinks = []kernelLink{
	{name: conformanceVRFRed, index: 10, table: 1001},
	{name: "blue", index: 11, table: 1002},
	{name: "eth1", index: 2, master: 10},
	{name: "eth2", index: 3, master: 11},
}

func readConformanceLinks(string) ([]kernelLink, error) {
	return conformanceHostLinks, nil
}

type reloadConformanceHarness struct {
	tx       *sdk.ConfigTx[instanceView]
	running  atomic.Pointer[instanceView]
	savedReg *ni.Registry
	prevTree map[string]any
}

func newReloadConformanceHarness() (registry.ReloadConformanceHarness, error) {
	h := &reloadConformanceHarness{
		savedReg: ni.GetRegistry(),
	}
	h.running.Store(&instanceView{kernel: readConformanceLinks})
	h.tx = sdk.NewConfigTx(instanceView{kernel: readConformanceLinks}, parseNetworkInstanceSections, h.install)
	return h, nil
}

func (h *reloadConformanceHarness) install(view instanceView) error {
	// Exercise the non-OS-gated collision check over the parsed instances.
	kinds, err := interfaceKinds()
	if err != nil {
		return err
	}
	if err := ni.ValidateInterfaceCollisions(view.instances, h.prevTree, kinds); err != nil {
		return err
	}
	view.kernel = readConformanceLinks
	ni.SetRegistry(view.instances)
	h.running.Store(&view)
	return nil
}

func (h *reloadConformanceHarness) Apply(_ context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, []string{ni.ConfigRoot, interfaceSection}, nil)
	if err != nil {
		return err
	}
	if err := h.tx.Verify(sections); err != nil {
		return err
	}
	prev := h.prevTree
	h.prevTree = tree
	if err := h.tx.Apply(); err != nil {
		h.prevTree = prev
		_ = h.tx.Rollback() //nolint:errcheck // best-effort rollback when apply fails
		return err
	}
	return nil
}

func (h *reloadConformanceHarness) Observe(_ context.Context) (any, error) {
	view := h.running.Load()
	_, data, err := view.handleCommand(cmdShowNetworkInstance, nil)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (h *reloadConformanceHarness) Close() error {
	ni.SetRegistry(h.savedReg)
	return nil
}
