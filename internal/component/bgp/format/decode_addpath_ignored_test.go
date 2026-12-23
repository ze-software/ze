package format

import (
	"slices"
	"testing"
)

// TestIgnoredAddPathShowsItsOctets renders the capabilities of an OPEN whose
// ADD-PATH holds Send/Receive 3 for IPv4 unicast and 4 for IPv6 unicast.
//
// VALIDATES: the OPEN event lists the capability once, under its code, with
// every received octet of the value.
// PREVENTS: the event naming a direction the session does not use, or omitting
// the tuple that made ze ignore the capability.
// MUTATION: without the mode check in capability.parseAddPath the event holds
// `addpath` with `ipv4/unicast send-receive` alone.
func TestIgnoredAddPathShowsItsOctets(t *testing.T) {
	got, _ := parseCapabilitiesFromOptParams([]byte{2, 10, 69, 8, 0, 1, 1, 3, 0, 2, 1, 4}, false)
	want := []DecodedCapability{{Code: 69, Name: "unknown-69", Value: "0001010300020104"}}
	if !slices.Equal(got, want) {
		t.Errorf("capabilities = %+v, want %+v", got, want)
	}
}
