package vpp

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type queueTestPluginServer struct {
	registry.PluginServerAccessor
}

func (queueTestPluginServer) Running() bool { return true }

// TestQueueCheckRefusesAboveTheNICMaximum verifies verifyVPPConfig refuses
// dpdk rx-queues and tx-queues above a kernel-bound NIC's channel maxima under
// diagnostic.HostVerdict, while accepting counts <= max and explicit 0.
//
// VALIDATES: AC-9, AC-10 -- InProcessConfigVerifier refuses rx-queues/tx-queues
// above NIC max with HostVerdict, naming N, max, PCI address, netdev, hostname,
// measuring process ("local process" vs "daemon"), and exact set fix.
// PREVENTS: over-maximum DPDK queue counts passing ze config validate/commit.
func TestQueueCheckRefusesAboveTheNICMaximum(t *testing.T) {
	probeCalls := 0
	origProbe := probeDPDKQueueBounds
	probeDPDKQueueBounds = func(pci string) dpdkNICQueueProbe {
		probeCalls++
		if pci != "0000:03:00.0" {
			return dpdkNICQueueProbe{}
		}
		return dpdkNICQueueProbe{
			state:  dpdkKernelDriver,
			driver: "ixgbe",
			netdev: "eth0",
			bounds: host.NICChannelBounds{MaxRx: 4, MaxTx: 8},
		}
	}
	t.Cleanup(func() { probeDPDKQueueBounds = origProbe })

	hostName, err := os.Hostname()
	if err != nil || hostName == "" {
		hostName = "unknown host"
	}

	t.Run("rx-queues above NIC max refused with local process", func(t *testing.T) {
		sections := []sdk.ConfigSection{{
			Root: componentVPP,
			Data: `{"vpp":{"enabled":"true","dpdk":{"interface":{"0000:03:00.0":{"name":"xe0","rx-queues":32}}}}}`,
		}}
		err := verifyVPPConfig(sections)
		if err == nil {
			t.Fatal("verifyVPPConfig accepted rx-queues 32 above NIC max 4, want refusal")
		}
		if !diagnostic.IsHostVerdict(err) {
			t.Errorf("error is not marked diagnostic.HostVerdict: %v", err)
		}
		msg := err.Error()
		for _, want := range []string{
			"32", "4", "0000:03:00.0", "eth0", hostName, "local process",
			"set vpp dpdk interface 0000:03:00.0 rx-queues 4",
		} {
			if !strings.Contains(msg, want) {
				t.Errorf("error %q missing %q", msg, want)
			}
		}
	})

	t.Run("tx-queues above NIC max refused with daemon measuring process", func(t *testing.T) {
		prevServer := registry.GetPluginServer()
		registry.SetPluginServer(queueTestPluginServer{})
		t.Cleanup(func() { registry.SetPluginServer(prevServer) })

		sections := []sdk.ConfigSection{{
			Root: componentVPP,
			Data: `{"vpp":{"enabled":"true","dpdk":{"interface":{"0000:03:00.0":{"name":"xe0","tx-queues":16}}}}}`,
		}}
		err := verifyVPPConfig(sections)
		if err == nil {
			t.Fatal("verifyVPPConfig accepted tx-queues 16 above NIC max 8, want refusal")
		}
		if !diagnostic.IsHostVerdict(err) {
			t.Errorf("error is not marked diagnostic.HostVerdict: %v", err)
		}
		msg := err.Error()
		for _, want := range []string{
			"16", "8", "0000:03:00.0", "eth0", hostName, "daemon",
			"set vpp dpdk interface 0000:03:00.0 tx-queues 8",
		} {
			if !strings.Contains(msg, want) {
				t.Errorf("error %q missing %q", msg, want)
			}
		}
	})

	t.Run("rx-queues and tx-queues at or below NIC max pass", func(t *testing.T) {
		sections := []sdk.ConfigSection{{
			Root: componentVPP,
			Data: `{"vpp":{"enabled":"true","dpdk":{"interface":{"0000:03:00.0":{"name":"xe0","rx-queues":4,"tx-queues":8}}}}}`,
		}}
		if err := verifyVPPConfig(sections); err != nil {
			t.Fatalf("verifyVPPConfig refused valid queue counts: %v", err)
		}
	})

	t.Run("explicit zero queues stay valid without probing host", func(t *testing.T) {
		probeCalls = 0
		sections := []sdk.ConfigSection{{
			Root: componentVPP,
			Data: `{"vpp":{"enabled":"true","dpdk":{"interface":{"0000:03:00.0":{"name":"xe0","rx-queues":0,"tx-queues":0}}}}}`,
		}}
		if err := verifyVPPConfig(sections); err != nil {
			t.Fatalf("verifyVPPConfig refused explicit 0 queues: %v", err)
		}
		if probeCalls != 0 {
			t.Errorf("probeCalls = %d, want 0 for explicit zero queues", probeCalls)
		}
	})
}

// TestQueueCheckRefusesNothingWhenDPDKBound verifies verifyVPPConfig accepts
// any queue count when the PCI device is bound to vfio-pci, unbound/missing,
// or has unreadable ETHTOOL_GCHANNELS bounds.
//
// VALIDATES: AC-11 -- vfio-pci and unreadable kernel/unbound devices refuse
// nothing at validate/commit.
// PREVENTS: valid DPDK configs failing validation once NICs move to vfio-pci
// or when a driver reports 0/EOPNOTSUPP channels.
func TestQueueCheckRefusesNothingWhenDPDKBound(t *testing.T) {
	for _, tc := range []struct {
		name  string
		probe dpdkNICQueueProbe
	}{
		{
			name: "vfio-pci bound",
			probe: dpdkNICQueueProbe{
				state:  dpdkBoundVFIO,
				driver: dpdkVFIODriver,
			},
		},
		{
			name: "unreadable kernel driver",
			probe: dpdkNICQueueProbe{
				state:    dpdkKernelDriver,
				driver:   "e1000",
				netdev:   "eth0",
				probeErr: errors.New("ETHTOOL_GCHANNELS: operation not supported"),
			},
		},
		{
			name: "unbound or missing PCI device",
			probe: dpdkNICQueueProbe{
				state:    dpdkUnboundOrMissing,
				probeErr: errors.New("no bound kernel driver"),
			},
		},
		{
			name: "zero reported channel maxima",
			probe: dpdkNICQueueProbe{
				state:  dpdkKernelDriver,
				driver: "virtio_net",
				netdev: "eth0",
				bounds: host.NICChannelBounds{MaxRx: 0, MaxTx: 0},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			origProbe := probeDPDKQueueBounds
			probeDPDKQueueBounds = func(string) dpdkNICQueueProbe { return tc.probe }
			t.Cleanup(func() { probeDPDKQueueBounds = origProbe })

			sections := []sdk.ConfigSection{{
				Root: componentVPP,
				Data: `{"vpp":{"enabled":"true","dpdk":{"interface":{"0000:03:00.0":{"name":"xe0","rx-queues":32,"tx-queues":16}}}}}`,
			}}
			if err := verifyVPPConfig(sections); err != nil {
				t.Fatalf("verifyVPPConfig(%s) returned %v, want nil", tc.name, err)
			}
		})
	}
}

// TestOptimizationLiveVerifyCarriesNoHostRead verifies live OnConfigure and
// OnConfigVerify transaction parsing/verification performs zero host queue
// channel reads.
//
// VALIDATES: AC-12, D-1 -- live boot/reload config verification omits host
// queue reads so lowered NIC maxima never block boot or reload.
// PREVENTS: accidentally calling verifyVPPDPDKQueues from VPPSettings.Validate
// or parseVPPTransaction.
func TestOptimizationLiveVerifyCarriesNoHostRead(t *testing.T) {
	origProbe := probeDPDKQueueBounds
	probeDPDKQueueBounds = func(pci string) dpdkNICQueueProbe {
		t.Fatalf("live transaction path must not read host DPDK queue bounds (called for %s)", pci)
		return dpdkNICQueueProbe{}
	}
	t.Cleanup(func() { probeDPDKQueueBounds = origProbe })

	sections := []sdk.ConfigSection{{
		Root: componentVPP,
		Data: `{"vpp":{"enabled":"true","dpdk":{"interface":{"0000:03:00.0":{"name":"xe0","rx-queues":32,"tx-queues":16}}}}}`,
	}}

	parsed, err := ParseConfigSections(sections)
	if err != nil {
		t.Fatalf("ParseConfigSections: %v", err)
	}
	if err := parsed.Validate(); err != nil {
		t.Fatalf("VPPSettings.Validate: %v", err)
	}
	txSettings, present, err := parseVPPTransaction(sections)
	if err != nil || !present || txSettings == nil {
		t.Fatalf("parseVPPTransaction = (%v, %v, %v), want valid present settings", txSettings, present, err)
	}

	c1, c2 := net.Pipe()
	t.Cleanup(func() {
		_ = c1.Close()
		_ = c2.Close()
	})
	p := sdk.NewWithConn(componentVPP, c1)
	runtime := newVPPLifecycle(context.Background(), func(context.Context, *VPPSettings, *startupRequirements, bool, chan<- startupSignal) error {
		return nil
	})
	cfgTx := newVPPConfigTx(runtime)
	cfgTx.Register(p)
	registerVPPVerifyWarnings(p, cfgTx)
	verify := vppConfigVerifyHandler(cfgTx)
	if _, err := verify(sections, nil); err != nil {
		t.Fatalf("live OnConfigVerifyWithContext failed: %v", err)
	}
}
