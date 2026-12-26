// Design: docs/architecture/l2tp/bng-5-pppoe.md -- kernel logical access binding

package kernel

import (
	"context"
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
)

// TestPrepareKeepsResolvedLinuxDevice observes the shared resolver's input and
// the actual OS identity exported to discovery and session construction.
func TestPrepareKeepsResolvedLinuxDevice(t *testing.T) {
	calls := 0
	access, err := prepareModelWithResolver(context.Background(), func() (iface.Backend, error) { return &prepareBackend{}, nil },
		func(name string) (iface.Binding, error) {
			calls++
			if name != "logical" {
				t.Errorf("resolver input=%q", name)
			}
			return testKernelBinding("logical", "actual0.10", 42, "02:03:04:05:06:07", 1500), nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("resolver calls=%d", calls)
	}
	if access.Device() != "actual0.10" {
		t.Fatalf("session device=%q", access.Device())
	}
	if access.ControlDevice() != "actual0.10" {
		t.Fatalf("control device=%q", access.ControlDevice())
	}
	if access.DiscoveryIfIndex() != 42 {
		t.Fatalf("discovery index=%d", access.DiscoveryIfIndex())
	}
	if access.Namespace() != "" {
		t.Fatalf("namespace=%q", access.Namespace())
	}
	if access.HWAddr() != [6]byte{2, 3, 4, 5, 6, 7} {
		t.Fatalf("MAC=%v", access.HWAddr())
	}
	if access.MTU() != 1500 {
		t.Fatalf("MTU=%d", access.MTU())
	}
	if err := access.Close(); err != nil {
		t.Fatal(err)
	}
	if err := access.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestPrepareRefusesUnreadableBinding checks backend/read errors preserve
// their identity and absent or malformed link facts never become an access.
func TestPrepareRefusesUnreadableBinding(t *testing.T) {
	want := errors.New("lookup refused")
	for _, stage := range []string{"backend", "resolve", "device", "index", "vpp-backend", "MAC", "EUI64", "MTU", "canceled"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			acquireBackend := func() (iface.Backend, error) {
				if stage == "backend" {
					return nil, want
				}
				return &prepareBackend{}, nil
			}
			access, err := prepareModelWithResolver(ctx, acquireBackend, func(string) (iface.Binding, error) {
				binding := testKernelBinding("logical", "eth0", 42, "02:03:04:05:06:07", 1500)
				switch stage {
				case "resolve":
					return iface.Binding{}, want
				case "device":
					binding.OsName = ""
				case "index":
					binding = testKernelBinding("logical", "eth0", 0, "02:03:04:05:06:07", 1500)
				case "vpp-backend":
					binding = iface.NewTestBinding("logical", "eth0", "vpp", 42)
					binding.OperMAC = "02:03:04:05:06:07"
					binding.MTU = 1500
				case "MAC":
					binding.OperMAC = "malformed"
				case "EUI64":
					binding.OperMAC = "02:03:04:05:06:07:08:09"
				case "MTU":
					binding.MTU = 0
				case "canceled":
					cancel()
				case "backend":
					t.Fatal("backend refusal reached resolver")
				}
				return binding, nil
			})
			if access != nil {
				t.Fatal("failed binding published")
			}
			if err == nil {
				t.Fatal("invalid binding accepted")
			}
			if stage == "backend" {
				if !errors.Is(err, want) {
					t.Fatalf("backend error lost: %v", err)
				}
			}
			if stage == "resolve" {
				if !errors.Is(err, want) {
					t.Fatalf("lookup error lost: %v", err)
				}
			}
			if stage == "canceled" {
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation lost: %v", err)
				}
			}
		})
	}
}

type prepareBackend struct{ iface.Backend }

func (*prepareBackend) Close() error { return nil }

func testKernelBinding(logical, osName string, index int, mac string, mtu int) iface.Binding {
	b := iface.NewTestBinding(logical, osName, Name, index)
	b.OperMAC = mac
	b.MTU = mtu
	return b
}

// prepareModelWithResolver retains the original resolution/parent-close test
// questions through the private preflight port. The uninitialized creator is
// not a valid native grant and these models never admit a session. Every
// model prepares the access named "logical".
func prepareModelWithResolver(ctx context.Context, acquire func() (iface.Backend, error),
	resolve func(string) (iface.Binding, error)) (dataplane.Access, error) {
	return prepareWithCreator(ctx, "logical", acquire, resolve,
		func(pppkernel.InterfaceOperations) (*pppkernel.UnitCreator, error) {
			return &pppkernel.UnitCreator{}, nil
		})
}
