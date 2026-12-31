//go:build integration && linux

// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- config-to-kernel tests.
// Related: pppoe_packets_integration_linux_test.go -- packet scenario.
// Related: pppoe_kernel_integration_linux_test.go -- installed-state scenario.

package iface_test

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	_ "github.com/ze-software/ze/internal/component/sysctl"
	"github.com/ze-software/ze/internal/core/kernelrelease"
)

// pppoeOperatorConfig declares the client's source device zec0, which
// pppoeac.OpenVeth creates, as a bare ethernet entry: source-interface must
// name an interface the config declares, and an entry with no unit leaves the
// device's addresses and MTU alone.
const pppoeOperatorConfig = `
interface {
    backend kernel;
    ethernet zec0 {
    }
    pppoe-client wan {
        source-interface zec0;
        authentication {
            username subscriber;
            password secret;
        }
        mtu 1450;
        route-priority 231;
    }
}
`

// startInterfaceConfig delivers operator config through the registered server runner.
// The caller MUST enter userns first and keep its peer alive until cleanup.
// Each caller runs in its own child process, isolating plugin-owned globals.
// The returned server takes a reload through ReloadConfig.
func startInterfaceConfig(t *testing.T, input string) *pluginserver.Server {
	t.Helper()
	loaded, err := config.LoadConfig(input, "", nil)
	if err != nil {
		t.Fatalf("load operator config: %v", err)
	}
	coordinator := plugin.NewCoordinator(loaded.Tree.ToPluginMap())
	dataPlane, refusal := pluginserver.ConfigDataPlane(loaded.Tree.ToMap())
	if refusal != nil {
		t.Fatalf("read the data plane: %v", refusal)
	}
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		Plugins:         loaded.Plugins,
		ConfiguredPaths: config.CollectContainerPaths(loaded.Tree),
		DataPlane:       dataPlane,
		ConfigNeedHolds: config.ConfigNeedHolds(loaded.Tree.ToMap()),
	}, coordinator)
	if err != nil {
		t.Fatalf("create plugin server: %v", err)
	}
	registry.SetPluginServer(srv)
	registry.SetEventBus(srv)
	mgr := pluginmgr.NewManager()
	if err := mgr.StartAll(t.Context(), srv, nil); err != nil {
		t.Fatalf("start plugin manager: %v", err)
	}
	srv.SetProcessSpawner(mgr)
	t.Cleanup(func() {
		srv.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Wait(ctx); err != nil {
			t.Errorf("stop plugin server: %v", err)
		}
		if raw := mgr.GetProcessManager(); raw != nil {
			pm, ok := raw.(*process.ProcessManager)
			if ok {
				for _, proc := range pm.AllProcesses() {
					if err := proc.WaitEngine(ctx); err != nil {
						t.Errorf("join plugin %s: %v", proc.Name(), err)
					}
				}
			} else {
				t.Errorf("plugin manager returned process manager type %T", raw)
			}
		}
		if err := mgr.StopAll(ctx); err != nil {
			t.Errorf("stop plugin manager: %v", err)
		}
	})
	if err := srv.StartWithContext(t.Context()); err != nil {
		t.Fatalf("start plugin server: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := srv.WaitForStartupComplete(ctx); err != nil {
		t.Fatalf("registered plugin startup: %v", err)
	}
	pm := srv.ProcessManager()
	if pm == nil {
		t.Fatal("config did not start a plugin process manager")
	}
	proc := pm.Get("interface")
	if proc == nil {
		t.Fatal("operator interface config did not auto-load the registered interface plugin")
	}
	if proc.Registration() == nil {
		t.Fatal("interface plugin did not complete registration")
	}
	return srv
}

// skipWithoutOriginalPPPSupport ends a PPPoE client test as a skip on a vendor
// kernel that lacks Ze's original-resource PPP support, naming that support:
// the client attaches its PPP channel through it, so the test cannot reach a
// verdict there. It asks the probe the client's own start asks
// (pppkernel.CheckOriginalPPPSupport), and a probe that answers nil lets the
// test run. On Ze's kernel, which carries the support, any refusal fails the
// test. On a vendor kernel, a refusal other than the support's absence (an
// inspection that could not answer establishes no absence) fails it. A kernel
// release that cannot be classified fails it too, since it names no kernel the
// skip is for. The caller MUST have entered userns.
func skipWithoutOriginalPPPSupport(t *testing.T) {
	t.Helper()
	err := pppkernel.CheckOriginalPPPSupport()
	if err == nil {
		return
	}
	var name unix.Utsname
	if unameErr := unix.Uname(&name); unameErr != nil {
		t.Fatalf("read the kernel release: %v\noriginal-resource PPP support: %v", unameErr, err)
	}
	release := unix.ByteSliceToString(name.Release[:])
	identity := kernelrelease.Classify(release)
	switch identity {
	case kernelrelease.IdentityZe:
		t.Fatalf("Ze kernel %s must carry original-resource PPP support:\n%v", release, err)
	case kernelrelease.IdentityVendor:
		if !pppkernel.OriginalPPPSupportAbsent(err) {
			t.Fatalf("kernel %s: Ze could not inspect original-resource PPP support,"+
				" which establishes no absence:\n%v", release, err)
		}
		t.Skipf("kernel %s lacks Ze's original-resource PPP support (PPPIOCGSUPPORT on /dev/ppp),"+
			" which the PPPoE client attaches its channel through and only Ze's runtime kernel"+
			" carries; this test reaches its verdict on Ze's kernel, in the QEMU guest of"+
			" ./le test qemu all:\n%v", release, err)
	case kernelrelease.IdentityUnknown, kernelrelease.IdentityUnspecified:
		t.Fatalf("kernel release %q classifies as %s, so no skip applies;"+
			" original-resource PPP support refused:\n%v", release, identity, err)
	default:
		t.Fatalf("kernel release %q: kernelrelease.Classify answered an invalid identity %d;"+
			" original-resource PPP support refused:\n%v", release, uint8(identity), err)
	}
}

// startPPPoEConfig starts a PPPoE client from operator config, after
// skipWithoutOriginalPPPSupport has judged the kernel.
func startPPPoEConfig(t *testing.T, input string) *pluginserver.Server {
	t.Helper()
	skipWithoutOriginalPPPSupport(t)
	if _, _, observed := iface.PPPoEStartupCountsForTest(); observed {
		t.Fatal("PPPoE startup observer already holds a delivery; use a fresh userns child")
	}
	srv := startInterfaceConfig(t, input)
	parsed, active, observed := iface.PPPoEStartupCountsForTest()
	if !observed {
		t.Fatal("registered interface config delivery did not reach PPPoE reconciliation")
	}
	if parsed != 1 {
		t.Fatalf("parsed %d PPPoE clients, want one", parsed)
	}
	if active != 1 {
		t.Fatalf("reconciler started %d clients, want one", active)
	}
	return srv
}
