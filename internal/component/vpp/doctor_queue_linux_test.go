//go:build linux

package vpp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

func buildVPPQueueTestTree(enabled, external bool, rx, tx string) *config.Tree {
	const pci = "0000:03:00.0"
	tree := config.NewTree()
	vppNode := tree.GetOrCreateContainer(componentVPP)
	if enabled {
		vppNode.Set("enabled", yangTrue)
	} else {
		vppNode.Set("enabled", "false")
	}
	if external {
		vppNode.Set("external", yangTrue)
	}
	dpdkNode := vppNode.GetOrCreateContainer("dpdk")
	ifaceNode := config.NewTree()
	ifaceNode.Set("name", "xe0")
	if rx != "" {
		ifaceNode.Set("rx-queues", rx)
	}
	if tx != "" {
		ifaceNode.Set("tx-queues", tx)
	}
	dpdkNode.AddListEntry("interface", pci, ifaceNode)
	return tree
}

// TestVPPQueueDoctorSilentOnVFIOAndWarnsWhenUnreadable verifies the
// vpp-dpdk-queues doctor check stays silent on vfio-pci-bound NICs and
// readable kernel-bound NICs, and warns under doctor-vpp-dpdk-queues-unreadable
// when a kernel-bound or unbound NIC's channel bounds cannot be read.
//
// VALIDATES: AC-11, D-3 -- silent on vfio-pci, warns with PCI address, cause,
// and valid fix when unreadable on kernel/unbound devices.
// PREVENTS: false alarms on running VPP routers whose NICs are bound to vfio-pci.
func TestVPPQueueDoctorSilentOnVFIOAndWarnsWhenUnreadable(t *testing.T) {
	const pci = "0000:03:00.0"

	t.Run("silent on vfio-pci even with high queue counts (D-3)", func(t *testing.T) {
		origProbe := probeDPDKQueueBounds
		probeDPDKQueueBounds = func(string) dpdkNICQueueProbe {
			return dpdkNICQueueProbe{state: dpdkBoundVFIO, driver: dpdkVFIODriver}
		}
		t.Cleanup(func() { probeDPDKQueueBounds = origProbe })

		tree := buildVPPQueueTestTree(true, false, "32", "16")
		if diags := checkVPPDPDKQueues(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
			t.Fatalf("vfio-pci produced diagnostics %+v, want silent", diags)
		}
	})

	t.Run("silent when readable (both within and above max)", func(t *testing.T) {
		origProbe := probeDPDKQueueBounds
		probeDPDKQueueBounds = func(string) dpdkNICQueueProbe {
			return dpdkNICQueueProbe{
				state:  dpdkKernelDriver,
				driver: "ixgbe",
				netdev: "eth0",
				bounds: host.NICChannelBounds{MaxRx: 4, MaxTx: 4},
			}
		}
		t.Cleanup(func() { probeDPDKQueueBounds = origProbe })

		for _, rx := range []string{"4", "32"} {
			tree := buildVPPQueueTestTree(true, false, rx, "")
			if diags := checkVPPDPDKQueues(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
				t.Fatalf("readable kernel NIC (rx=%s) produced diagnostics %+v, want silent", rx, diags)
			}
		}
	})

	for _, tc := range []struct {
		name      string
		rx, tx    string
		probe     dpdkNICQueueProbe
		wantCause string
		wantFix   string
	}{
		{
			name: "kernel driver ethtool error",
			rx:   "8",
			probe: dpdkNICQueueProbe{
				state:    dpdkKernelDriver,
				driver:   "e1000",
				netdev:   "eth0",
				probeErr: errors.New("operation not supported"),
			},
			wantCause: "operation not supported",
			wantFix:   "set vpp dpdk interface 0000:03:00.0 rx-queues 0",
		},
		{
			name: "zero receive channel max for configured rx-queues",
			rx:   "8",
			probe: dpdkNICQueueProbe{
				state:  dpdkKernelDriver,
				driver: "virtio_net",
				netdev: "eth0",
				bounds: host.NICChannelBounds{MaxRx: 0, MaxTx: 4},
			},
			wantCause: "no receive channel maximum",
			wantFix:   "set vpp dpdk interface 0000:03:00.0 rx-queues 0",
		},
		{
			name: "unbound device for configured tx-queues",
			tx:   "4",
			probe: dpdkNICQueueProbe{
				state:    dpdkUnboundOrMissing,
				probeErr: errors.New("PCI device 0000:03:00.0 has no bound kernel driver"),
			},
			wantCause: "no bound kernel driver",
			wantFix:   "set vpp dpdk interface 0000:03:00.0 tx-queues 0",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			origProbe := probeDPDKQueueBounds
			probeDPDKQueueBounds = func(string) dpdkNICQueueProbe { return tc.probe }
			t.Cleanup(func() { probeDPDKQueueBounds = origProbe })

			tree := buildVPPQueueTestTree(true, false, tc.rx, tc.tx)
			diags := checkVPPDPDKQueues(diagnostic.DoctorCheckContext{Tree: tree})
			if len(diags) != 1 {
				t.Fatalf("diagnostics = %d, want 1: %+v", len(diags), diags)
			}
			d := diags[0]
			if d.Code != doctorVPPDPDKQueuesUnreadableCode {
				t.Errorf("Code = %q, want %q", d.Code, doctorVPPDPDKQueuesUnreadableCode)
			}
			if d.Severity != diagnostic.SeverityWarning {
				t.Errorf("Severity = %q, want %q", d.Severity, diagnostic.SeverityWarning)
			}
			if !strings.Contains(d.Message, pci) || !strings.Contains(d.Message, tc.wantCause) {
				t.Errorf("Message %q missing PCI %q or cause %q", d.Message, pci, tc.wantCause)
			}
			if d.Fix != tc.wantFix {
				t.Errorf("Fix = %q, want %q", d.Fix, tc.wantFix)
			}
		})
	}

	t.Run("silent when disabled, external, or explicit zero queues", func(t *testing.T) {
		origProbe := probeDPDKQueueBounds
		probeDPDKQueueBounds = func(string) dpdkNICQueueProbe {
			t.Fatal("probeDPDKQueueBounds must not run when disabled/external/zero")
			return dpdkNICQueueProbe{}
		}
		t.Cleanup(func() { probeDPDKQueueBounds = origProbe })

		for _, tree := range []*config.Tree{
			nil,
			buildVPPQueueTestTree(false, false, "8", ""),
			buildVPPQueueTestTree(true, true, "8", ""),
			buildVPPQueueTestTree(true, false, "0", "0"),
		} {
			if diags := checkVPPDPDKQueues(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
				t.Errorf("unexpected diagnostics: %+v", diags)
			}
		}
	})

	t.Run("nativeProbeDPDKQueueBounds sysfs driver classification", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv(hostRootEnv, root)
		env.ResetCache()
		t.Cleanup(env.ResetCache)

		vfioPCI := "0000:05:00.0"
		vfioDir := filepath.Join(root, "sys", "bus", "pci", "devices", vfioPCI)
		if err := os.MkdirAll(vfioDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../../../../bus/pci/drivers/vfio-pci", filepath.Join(vfioDir, "driver")); err != nil {
			t.Fatal(err)
		}
		gotVFIO := nativeProbeDPDKQueueBounds(vfioPCI)
		if gotVFIO.state != dpdkBoundVFIO || gotVFIO.probeErr != nil {
			t.Fatalf("vfio probe = %+v, want dpdkBoundVFIO without error", gotVFIO)
		}

		kernPCI := "0000:06:00.0"
		kernDir := filepath.Join(root, "sys", "bus", "pci", "devices", kernPCI)
		if err := os.MkdirAll(filepath.Join(kernDir, "net", "ens3"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../../../../bus/pci/drivers/virtio-pci", filepath.Join(kernDir, "driver")); err != nil {
			t.Fatal(err)
		}
		origDetect := detectNICChannelBounds
		detectNICChannelBounds = func(ifname string) (host.NICChannelBounds, error) {
			if ifname != "ens3" {
				t.Fatalf("ifname = %q, want ens3", ifname)
			}
			return host.NICChannelBounds{MaxRx: 4, MaxTx: 2}, nil
		}
		t.Cleanup(func() { detectNICChannelBounds = origDetect })

		gotKern := nativeProbeDPDKQueueBounds(kernPCI)
		if gotKern.state != dpdkKernelDriver || gotKern.netdev != "ens3" || gotKern.bounds.MaxRx != 4 || gotKern.bounds.MaxTx != 2 {
			t.Fatalf("kernel probe = %+v, want dpdkKernelDriver ens3 (4,2)", gotKern)
		}
	})
}
