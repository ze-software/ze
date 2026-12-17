package ribrows

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
)

// testAttributes stands for a producer's own fields under attributes.
type testAttributes struct {
	Level string `json:"level,omitempty"`
}

// coreKeys are the fourteen core keys of every row, in their JSON order (E-1).
var coreKeys = []string{"prefix", "family", "protocol", "selected", "next-hop", "interface",
	"distance", "metric", "age", "table", "route-type", "hidden", "hidden-reason", "ecmp-paths"}

// VALIDATES: a row encodes every core key, in the D-3 order, then attributes;
// a key the producer holds no value for is null, while a value that is zero
// (distance 0, metric 0) is written as that zero.
// PREVENTS: an omitted core key, a zero written for an absent value, a null
// written for a real zero, and the producer's fields mixed into the core keys.
func TestRowEncodesCoreKeysAndNulls(t *testing.T) {
	bare := Row[testAttributes]{
		Prefix: netip.MustParsePrefix("10.0.0.0/24"), Family: family.IPv4Unicast, Protocol: "isis", Selected: true,
	}
	encoded, err := json.Marshal(bare)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	want := `{"prefix":"10.0.0.0/24","family":"ipv4/unicast","protocol":"isis","selected":true,` +
		`"next-hop":null,"interface":null,"distance":null,"metric":0,"age":null,"table":null,` +
		`"route-type":null,"hidden":false,"hidden-reason":null,"ecmp-paths":null,"attributes":{}}`
	if string(encoded) != want {
		t.Fatalf("row with no values:\n got %s\nwant %s", encoded, want)
	}

	full := Row[testAttributes]{
		Prefix: netip.MustParsePrefix("2001:db8::/32"), Family: family.IPv6Unicast, Protocol: "static",
		NextHop: Address(netip.MustParseAddr("2001:db8::1")), Interface: "eth0", Distance: DistanceOf(0),
		Metric: 7, Table: "default", RouteType: "external-2", Hidden: true, HiddenReason: "rib import", ECMPPaths: 2,
		Attributes: testAttributes{Level: "level-2"},
	}
	encoded, err = json.Marshal(full)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	want = `{"prefix":"2001:db8::/32","family":"ipv6/unicast","protocol":"static","selected":false,` +
		`"next-hop":"2001:db8::1","interface":"eth0","distance":0,"metric":7,"age":null,"table":"default",` +
		`"route-type":"external-2","hidden":true,"hidden-reason":"rib import","ecmp-paths":2,"attributes":{"level":"level-2"}}`
	if string(encoded) != want {
		t.Fatalf("row with every value:\n got %s\nwant %s", encoded, want)
	}
	at := 0
	for _, key := range coreKeys {
		next := bytes.Index(encoded[at:], []byte(`"`+key+`":`))
		if next < 0 {
			t.Fatalf("core key %s missing or out of order in %s", key, encoded)
		}
		at += next
	}
}

// VALIDATES: CoreColumns answers the fourteen core keys in their JSON order,
// the columns every producer of show rib rows declares, and hands each caller
// its own slice.
// PREVENTS: a producer's column declaration drifting from the row it answers
// with, and one caller's edit of the slice reaching another caller.
func TestCoreColumnsAreTheCoreKeysInOrder(t *testing.T) {
	columns := CoreColumns()
	if !slices.Equal(columns, coreKeys) {
		t.Fatalf("CoreColumns() = %q, want the fourteen core keys in their JSON order %q", columns, coreKeys)
	}
	columns[0] = "edited"
	if again := CoreColumns(); !slices.Equal(again, coreKeys) {
		t.Fatalf("CoreColumns() after a caller edited its slice = %q, want %q", again, coreKeys)
	}
}
