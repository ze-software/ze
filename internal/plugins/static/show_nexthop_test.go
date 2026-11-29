package static

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

// VALIDATES: `show static` names a next hop's gateway only when it has one: an
// interface-only next hop shows its interface and no address key.
// PREVENTS: the zero netip.Addr reaching the operator as "address":"invalid IP"
// for `next { interface <name> { } }`, a value nobody configured.
func TestShowRoutesOmitsTheAddressOfAnInterfaceOnlyNextHop(t *testing.T) {
	if got := showNHAddress(netip.Addr{}); got != "" {
		t.Fatalf("an interface-only next hop displays address %q, want none", got)
	}
	if got := showNHAddress(netip.MustParseAddr("192.0.2.1")); got != "192.0.2.1" {
		t.Fatalf("a gateway next hop displays address %q, want 192.0.2.1", got)
	}

	rm := newIsolationManager(&selectiveFailBackend{})
	_ = rm.applyRoutes([]staticRoute{ifaceNextHop("203.0.113.0/24")}) //nolint:errcheck // the absent device skips the route; the skipped row is the one under test
	rows := rm.showRoutes()
	if len(rows) != 1 || len(rows[0].NextHops) != 1 {
		t.Fatalf("showRoutes returned %+v, want one row with one next hop", rows)
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	if strings.Contains(text, `"address"`) {
		t.Fatalf("an interface-only next hop carries an address key: %s", text)
	}
	if !strings.Contains(text, `"interface":"`+absentDevice+`"`) {
		t.Fatalf("the next hop lost its interface: %s", text)
	}
}
