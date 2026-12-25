// Design: docs/architecture/l2tp/bng-5-pppoe.md -- a reload that starts PPPoE after a start it refused
// Related: subsystem_refused_start_test.go -- the reloads that leave it down

//go:build linux

package pppoe

import (
	"context"
	"errors"
	"testing"

	"golang.org/x/sys/unix"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
)

// VALIDATES: after a refused Start, a commit that names an access interface the
// backend can prepare starts the real subsystem: its service is published and
// its workers run on the discovery socket. Stop then ends them and releases the
// access once, and a later reload starts PPPoE again.
// PREVENTS: a corrected commit accepted while PPPoE stays down, and a rollback
// of that commit after which no later commit can start it.
func TestPPPoECorrectedReloadStartsDiscovery(t *testing.T) {
	ctx := context.Background()
	const present = "zepresent0"
	cause := errors.New("no such device")
	var owners []*accessConfigurationOwner
	selectAccessConfigurationBackend(t, accessConfigurationBackend(t,
		func(_ context.Context, name string) (dataplane.Access, error) {
			if name != present {
				return nil, cause
			}
			owner := &accessConfigurationOwner{}
			owners = append(owners, owner)
			return accessConfigurationFixture(t, owner, name, "", 7), nil
		}))

	// An ordinary datagram socket that nothing sends to: the reader polls it
	// as it polls an idle discovery socket, and it needs no privilege.
	original := openDiscoverySocketFn
	t.Cleanup(func() { openDiscoverySocketFn = original })
	openDiscoverySocketFn = func(string) (int, error) {
		return unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	}

	sub := NewSubsystem(Parameters{Enabled: true, Interfaces: []InterfaceConfig{{Name: absentAccess}}})
	requireAbsentAccessRefusal(t, sub.Start(ctx, nil, nil), cause)
	if LookupService() != nil {
		t.Fatal("a refused start published the PPPoE service")
	}

	cp := zeconfig.NewProvider()
	cp.SetRoot(SubsystemName, map[string]any{
		"enabled":   "true",
		"interface": map[string]any{present: map[string]any{}},
	})
	for attempt := 1; attempt <= 2; attempt++ {
		if err := sub.Reload(ctx, cp); err != nil {
			t.Fatalf("Reload %d with a corrected interface: %v", attempt, err)
		}
		service := LookupService()
		if service == nil {
			t.Fatalf("Reload %d published no PPPoE service", attempt)
		}
		interfaces := service.Snapshot().Interfaces
		if len(interfaces) != 1 {
			t.Fatalf("Reload %d serves %d interfaces, want 1", attempt, len(interfaces))
		}
		if interfaces[0].Name != present {
			t.Errorf("Reload %d serves %q, want %q", attempt, interfaces[0].Name, present)
		}

		if err := sub.Stop(ctx); err != nil {
			t.Fatalf("Stop %d: %v", attempt, err)
		}
		if LookupService() != nil {
			t.Fatalf("Stop %d left the PPPoE service published", attempt)
		}
		if len(owners) != attempt {
			t.Fatalf("prepared accesses = %d, want %d", len(owners), attempt)
		}
		if owners[attempt-1].closes != 1 {
			t.Errorf("access closes after Stop %d = %d, want 1", attempt, owners[attempt-1].closes)
		}
	}
}
