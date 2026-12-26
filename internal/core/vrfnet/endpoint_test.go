package vrfnet

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// endpointIn is the endpoint of address in the instance with this name.
func endpointIn(t *testing.T, instance, address string) Endpoint {
	t.Helper()
	scope, err := networkinstance.ScopeFromWire(&instance)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := NewEndpoint(scope, address)
	if err != nil {
		t.Fatal(err)
	}
	return endpoint
}

// VALIDATES: spec-vrf-management-listeners AC-7 and AC-3: the text of an endpoint of the
// default instance is the address alone, and that of another one names the instance after the
// address. The device is the name of the instance, and empty for the default one.
// PREVENTS: a text that changes for each router with no instance, and a socket that looks for
// a device named "default".
//
// MUTATION: take the IsDefault branch out of String (the text names "default"), or the one out
// of Device (the device is "default").
func TestEndpointText(t *testing.T) {
	for _, tc := range []struct {
		instance, address, text, device string
	}{
		{"default", "192.0.2.1:22", "192.0.2.1:22", ""},
		{"mgmt", "192.0.2.1:22", "192.0.2.1:22 in network instance mgmt", "mgmt"},
		{"mgmt", "[::]:22", "[::]:22 in network instance mgmt", "mgmt"},
	} {
		endpoint := endpointIn(t, tc.instance, tc.address)
		if got := endpoint.String(); got != tc.text {
			t.Errorf("the text of %s in %s is %q, want %q", tc.address, tc.instance, got, tc.text)
		}
		if got := endpoint.Device(); got != tc.device {
			t.Errorf("the device of %s in %s is %q, want %q", tc.address, tc.instance, got, tc.device)
		}
		if got := endpoint.Address(); got != tc.address {
			t.Errorf("the address is %q, want %q", got, tc.address)
		}
	}
}

// VALIDATES: spec-vrf-management-listeners R-1: one address in two instances is two keys of a
// map, and an endpoint made twice is one. An endpoint with no instance, or with no address, is
// refused, and so is the zero one.
// PREVENTS: a move of a listener between two instances that looks like no change, and an
// instance that is lost and read as the default one.
//
// MUTATION: leave the scope out of the Endpoint that NewEndpoint makes (every case is refused),
// or take the check of the scope or that of the address out of Validate.
func TestEndpointIsAKey(t *testing.T) {
	const address = "192.0.2.1:22"
	seen := map[Endpoint]bool{
		endpointIn(t, "default", address): true,
		endpointIn(t, "mgmt", address):    true,
	}
	if len(seen) != 2 {
		t.Errorf("one address in two instances makes %d keys, want 2", len(seen))
	}
	if !seen[endpointIn(t, "mgmt", address)] {
		t.Error("an endpoint made again is not found")
	}

	if _, err := NewEndpoint(networkinstance.Scope{}, address); !errors.Is(err, networkinstance.ErrUnstatedScope) {
		t.Errorf("an endpoint with no instance gives %v, want %v", err, networkinstance.ErrUnstatedScope)
	}
	if _, err := NewEndpoint(networkinstance.DefaultScope(), ""); !errors.Is(err, errNoAddress) {
		t.Errorf("an endpoint with no address gives %v, want %v", err, errNoAddress)
	}
	if err := (Endpoint{}).Validate(); err == nil {
		t.Error("the zero endpoint is accepted")
	}
}
