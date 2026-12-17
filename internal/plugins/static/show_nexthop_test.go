package static

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// VALIDATES: `show rib static` names a next hop's gateway only when it has
// one: the row of an interface-only next hop carries its interface and a null
// next-hop.
// PREVENTS: the zero netip.Addr reaching the operator as "invalid IP" for
// `next { interface <name> { } }`, a value nobody configured.
func TestShowRIBStaticInterfaceOnlyNextHopHasNoAddress(t *testing.T) {
	rm := newIsolationManager(&selectiveFailBackend{})
	_ = rm.applyRoutes([]staticRoute{ifaceNextHop("203.0.113.0/24")}) //nolint:errcheck // the absent device skips the route; the skipped row is the one under test
	rows := rm.ribRows(&ribrows.Query{})
	if len(rows) != 1 {
		t.Fatalf("ribRows returned %+v, want one row for the one next hop", rows)
	}
	encoded, err := json.Marshal(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	if !strings.Contains(text, `"next-hop":null`) {
		t.Fatalf("an interface-only next hop does not carry a null next-hop: %s", text)
	}
	if strings.Contains(text, `invalid IP`) {
		t.Fatalf("an interface-only next hop displays the zero address: %s", text)
	}
	if !strings.Contains(text, `"interface":"`+absentDevice+`"`) {
		t.Fatalf("the next hop lost its interface: %s", text)
	}
}
