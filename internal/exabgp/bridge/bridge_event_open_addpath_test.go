package bridge

import (
	"reflect"
	"testing"
)

// TestIgnoredAddPathReadsAsExaBGPShowsIt renders the ADD-PATH of an OPEN event
// whose value ze ignores, which the event carries as octets in hex, on both
// encoders.
//
// VALIDATES: every family is shown with ExaBGP's word for its value, `disabled`
// for 0 and `invalid (<n>)` past 3 (ExaBGP main,
// src/exabgp/bgp/message/open/capability/addpath.py, AddPath.named), and a valid
// capability beside it is unchanged.
// PREVENTS: the octets read as a family name.
// MUTATION: handing values to familyKeyedBody unread gives one member named by
// the hex.
func TestIgnoredAddPathReadsAsExaBGPShowsIt(t *testing.T) {
	list := []any{
		map[string]any{"code": float64(69), "name": "addpath", "value": "ipv4/multicast receive"},
		map[string]any{"code": float64(69), "name": "unknown-69", "value": "00010103" + "00020104" + "00020200"},
	}

	got := openCapabilitiesJSON(list, FormatV4JSON)
	want := map[string]any{"69": map[string]any{
		"name":           "addpath",
		"ipv4/multicast": "receive",
		"ipv4/unicast":   "send/receive",
		"ipv6/unicast":   "invalid (4)",
		"ipv6/multicast": "disabled",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("JSON capabilities = %v\nwant %v", got, want)
	}

	const wantText = "addpath(receive ipv4 multicast,send/receive ipv4 unicast,invalid (4) ipv6 unicast,disabled ipv6 multicast)"
	if text := string(appendCapabilitiesText(nil, list)); text != wantText {
		t.Errorf("text capabilities = %q\nwant %q", text, wantText)
	}
}
