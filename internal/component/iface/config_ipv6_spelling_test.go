// Design: docs/architecture/iface/management.md -- Restoring configured IPv6 addresses
//
// VALIDATES: an IPv6 address the config spells in a long form is the address
// the device already holds, so an apply neither adds it again nor removes it.
// PREVENTS: a daemon restart that fails with "file exists" because the config
// says fd00:0::1/64 and the kernel lists fd00::1/64.

package iface

import (
	"slices"
	"testing"
)

func TestIPv6AddressSpellingMatchesTheDevice(t *testing.T) {
	for _, spelling := range []string{"fd00:0::1/64", "FD00::1/64", "fd00:0:0:0:0:0:0:1/64"} {
		b := &fakeBackend{}
		b.ensureMaps()
		b.ifaces["lan0"] = fakeIface{name: "lan0", linkType: "dummy"}
		b.addrs["lan0"] = []string{"fd00::1/64"}

		cfg := mustParseIfaceJSON(t, `{"interface": {"dummy": {"lan0": {"unit": {"0": {"ipv6": {"address": ["`+spelling+`"]}}}}}}}`)
		if errs := applyConfig(cfg, nil, b); len(errs) > 0 {
			t.Fatalf("%s: applyConfig: %v", spelling, errs)
		}
		if got := b.addrs["lan0"]; !slices.Equal(got, []string{"fd00::1/64"}) {
			t.Errorf("%s: device holds %v, want the one address it already had", spelling, got)
		}
	}
}
