package network

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

// TestAddressWatchRegistry proves the one-slot address watcher registry: with
// nothing registered WatchAddresses answers ErrAddressWatchNotRegistered,
// never a channel that stays silent; once registered it calls the watcher; a
// second registration and a nil watcher are build defects. The slot is saved
// and restored around the test, because the kernel backend fills it at
// init() in a binary that links it.
func TestAddressWatchRegistry(t *testing.T) {
	addressWatch.Lock()
	saved := addressWatch.watch
	addressWatch.watch = nil
	addressWatch.Unlock()
	t.Cleanup(func() {
		addressWatch.Lock()
		addressWatch.watch = saved
		addressWatch.Unlock()
	})

	changes, err := WatchAddresses(context.Background())
	if !errors.Is(err, ErrAddressWatchNotRegistered) {
		t.Fatalf("unregistered watch answered %v, want ErrAddressWatchNotRegistered", err)
	}
	if changes != nil {
		t.Fatal("unregistered watch answered a channel")
	}

	want := make(chan struct{})
	RegisterAddressWatcher(func(context.Context) (<-chan struct{}, error) { return want, nil })
	got, err := WatchAddresses(context.Background())
	if err != nil {
		t.Fatalf("registered watch: %v", err)
	}
	if got != want {
		t.Fatal("WatchAddresses did not answer the registered watcher's channel")
	}

	for name, register := range map[string]func(){
		"second": func() { RegisterAddressWatcher(func(context.Context) (<-chan struct{}, error) { return want, nil }) },
		"nil":    func() { RegisterAddressWatcher(nil) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("registration did not panic")
				}
			}()
			register()
		})
	}
}

// TestOwedAddressRegistry checks the one-slot registry of the owed question.
// The slot is saved and restored, because the interface component fills it at
// init() in a binary that links it.
//
// VALIDATES: spec-bgp-netns AC-12 -- an unregistered owner answers no, and a
// registered one is asked with the address as the caller gave it.
// PREVENTS: a build without the interface component whose BGP waits for ever
// for an address that nothing will configure.
//
// MUTATION: answer true for an empty slot and the first check fails.
func TestOwedAddressRegistry(t *testing.T) {
	addressOwed.Lock()
	saved := addressOwed.owed
	addressOwed.owed = nil
	addressOwed.Unlock()
	t.Cleanup(func() {
		addressOwed.Lock()
		addressOwed.owed = saved
		addressOwed.Unlock()
	})

	owed := netip.MustParseAddr("fe80::1%eth0")
	if AddressOwed(owed) {
		t.Fatal("an unregistered owner owes an address")
	}

	RegisterAddressOwed(func(addr netip.Addr) bool { return addr == owed })
	if !AddressOwed(owed) {
		t.Fatal("the registered reader was not asked, or lost the zone")
	}
	if other := netip.MustParseAddr("192.0.2.1"); AddressOwed(other) {
		t.Fatalf("%s is owed, and the reader says no", other)
	}

	for name, reader := range map[string]AddressOwedReader{
		"second": func(netip.Addr) bool { return true },
		"nil":    nil,
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("registration did not panic")
				}
			}()
			RegisterAddressOwed(reader)
		})
	}
}
