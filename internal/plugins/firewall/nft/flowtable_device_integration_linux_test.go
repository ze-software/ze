// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- a flowtable and a network device that does not exist
// Related: backend_linux.go -- applyFlowtable, which gives the devices of a flowtable to the kernel
// Related: integration_linux_test.go -- the backend and the readback helpers

//go:build linux

package firewallnft

import (
	"errors"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/test/kernelfeature"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	flowtableDeviceChain = "forward"
	flowtableDeviceName  = "fast"
	// flowtableAbsentDevice is the name of no device in the namespace of the
	// test, and the start of none: the vendored library sends a device name
	// without its end byte.
	flowtableAbsentDevice = "zeabsent0"
)

// VALIDATES: on the kernel that runs the test, Ze can load a flowtable that
// holds no device, together with the rule that offloads to it. The design
// leaves each missing device out, so this has to hold on every kernel that Ze
// supports.
// PREVENTS: a firewall that leaves every device of a flowtable out and is then
// refused as a whole, because one refused flowtable refuses the batch.
//
// The answer for a missing device is not the same on every kernel. The sources
// say that Linux v5.14 to v6.15 refuse it with ENOENT, and that v6.16 and later
// take it. The test logs the release and the answer, and checks what each
// answer leaves in the kernel. Any other answer fails, because nobody read one.
//
// A kernel without flowtables answers ENOENT too, so the first subtest loads a
// flowtable on a device that exists. Without it the other two prove nothing.
//
// The test calls no withNftNetNS: userns.Enter gives this process a namespace
// of its own, which the goroutine of each subtest shares.
func TestIntegrationFlowtableWithoutItsCard(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	raw, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		t.Fatalf("read the release of the kernel: %v", err)
	}
	release := strings.TrimSpace(string(raw))
	b := newNftIntegrationBackend(t)

	controlled := t.Run("control: a device that exists", func(t *testing.T) {
		const table = "ze_fw_ft_present"
		if err := b.Apply(flowtableDeviceTables(table, "lo")); err != nil {
			t.Fatalf("Linux %s refuses a flowtable on lo: %v%s", release, err,
				kernelfeature.Explain("CONFIG_NF_FLOW_TABLE", "CONFIG_NF_FLOW_TABLE_INET", "CONFIG_NFT_FLOW_OFFLOAD"))
		}
		requireFlowtableOffload(t, table)
	})
	if !controlled {
		t.Fatal("this kernel takes no flowtable, so it cannot say what it does with a missing device")
	}

	t.Run("no device", func(t *testing.T) {
		const table = "ze_fw_ft_empty"
		if err := b.Apply(flowtableDeviceTables(table)); err != nil {
			t.Fatalf("Linux %s refuses a flowtable with no device: %v", release, err)
		}
		t.Logf("A-3: Linux %s, flowtable with no device: accepted", release)
		requireFlowtableOffload(t, table)
	})

	t.Run("a device that does not exist", func(t *testing.T) {
		const table = "ze_fw_ft_absent"
		err := b.Apply(flowtableDeviceTables(table, flowtableAbsentDevice))
		switch {
		case err == nil:
			t.Logf("A-3: Linux %s, flowtable with a missing device: accepted", release)
			requireFlowtableOffload(t, table)
		case errors.Is(err, unix.ENOENT):
			t.Logf("A-3: Linux %s, flowtable with a missing device: refused: %v", release, err)
			if _, held := nftIntegrationTableNames(t)[table]; held {
				t.Errorf("Linux %s refused the flowtable and holds table %s: part of the batch is loaded", release, table)
			}
		default:
			t.Fatalf("Linux %s answers a flowtable with a missing device with neither success nor ENOENT: %v", release, err)
		}
	})
}

// requireFlowtableOffload fails the test unless the kernel holds the flowtable
// of table and the rule that offloads to it.
func requireFlowtableOffload(t *testing.T, table string) {
	t.Helper()
	if target := nftIntegrationOffloadTarget(t, table, flowtableDeviceChain); target != flowtableDeviceName {
		t.Fatalf("the rule of %s offloads to %q, want %q", table, target, flowtableDeviceName)
	}
}

// flowtableDeviceTables is one table with a flowtable on devices and a forward
// rule that offloads to it.
func flowtableDeviceTables(name string, devices ...string) []firewall.Table {
	return []firewall.Table{{
		Name:   name,
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{{
			Name:     flowtableDeviceChain,
			IsBase:   true,
			Type:     firewall.ChainFilter,
			Hook:     firewall.HookForward,
			Priority: 0,
			Policy:   firewall.PolicyAccept,
			Terms: []firewall.Term{{
				Name:    "offload",
				Actions: []firewall.Action{firewall.FlowOffload{FlowtableName: flowtableDeviceName}},
			}},
		}},
		Flowtables: []firewall.Flowtable{{
			Name:     flowtableDeviceName,
			Hook:     firewall.HookIngress,
			Priority: 0,
			Devices:  devices,
		}},
	}}
}
