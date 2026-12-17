// Design: docs/functional-tests.md -- compiled observers refuse incomplete answers.
// Related: blackhole_honor.go -- typed replacement for the three live CLI assertions.

package fixture

import (
	"encoding/json"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
)

// blackholeHonorRIBControl is the `show rib | best` answer of the scenario's
// steady state, in the routes envelope show_rib.go writes: the SDK cover the
// system RIB installed as unicast at the static distance, the two wire routes
// inside the authorized block discarded, and the outside one forwarding with
// no forwarding action.
const blackholeHonorRIBControl = `{"routes":[
 {"prefix":"1.1.1.0/24","family":"ipv4/unicast","protocol":"static","selected":true,"next-hop":null,"interface":"blackhole-fixture0","distance":10,"metric":0,"age":null,"table":"default","route-type":null,"hidden":false,"hidden-reason":null,"ecmp-paths":null,"attributes":{"instance":7999,"forwarding-action":"unicast","priority":10}},
 {"prefix":"10.0.0.1/32","family":"ipv4/unicast","protocol":"bgp","selected":true,"next-hop":"1.1.1.1","interface":null,"distance":200,"metric":0,"age":null,"table":"default","route-type":null,"hidden":false,"hidden-reason":null,"ecmp-paths":null,"attributes":{"instance":1,"forwarding-action":"blackhole","priority":200}},
 {"prefix":"192.0.2.1/32","family":"ipv4/unicast","protocol":"bgp","selected":true,"next-hop":"1.1.1.1","interface":null,"distance":200,"metric":0,"age":null,"table":"default","route-type":null,"hidden":false,"hidden-reason":null,"ecmp-paths":null,"attributes":{"instance":1,"priority":200}},
 {"prefix":"10.0.0.2/32","family":"ipv4/unicast","protocol":"bgp","selected":true,"next-hop":"1.1.1.1","interface":null,"distance":200,"metric":0,"age":null,"table":"default","route-type":null,"hidden":false,"hidden-reason":null,"ecmp-paths":null,"attributes":{"instance":1,"forwarding-action":"blackhole","priority":200}}
],"routes-total":4,"prefixes-total":4,"routes-selected":4}`

// TestBlackholeHonorRIBFailsClosed decodes the control answer through the
// observer's own reader, changes one fact of it, and runs the observer's two
// checks over the result.
//
// VALIDATES: the observer accepts the scenario's steady state, and refuses an
// answer that misses a route or a key, names a prefix or protocol outside the
// scenario, discards the outside route, or forwards one the agreement covers.
// PREVENTS: an observer that reads a forwarding action written null, or one
// left out, as the answer it waits for.
func TestBlackholeHonorRIBFailsClosed(t *testing.T) {
	two := 2
	wrongHop := "192.0.2.254"
	for _, name := range []string{"valid", "missing-cover", "missing-wire-route", "unknown-prefix", "duplicate-prefix", "missing-family", "missing-protocol", "missing-priority", "outside-null-action", "outside-discard", "outside-ecmp-group", "custom-community-ordinary", "missing-next-hop", "wrong-next-hop", "changed-cover"} {
		t.Run(name, func(t *testing.T) {
			rows, err := blackholeHonorRows(json.RawMessage(blackholeHonorRIBControl))
			if err != nil {
				t.Fatal(err)
			}
			switch name {
			case "valid":
			case "missing-cover":
				rows = rows[1:]
			case "missing-wire-route":
				rows = rows[:3]
			case "unknown-prefix":
				rows[3].Prefix = "203.0.113.1/32"
			case "duplicate-prefix":
				rows[3] = rows[1]
			case "missing-family":
				rows[1].Family = family.Family{}
			case "missing-protocol":
				rows[1].Protocol = ""
			case "missing-priority":
				rows[1].Attributes.Priority = nil
			case "outside-null-action":
				rows[2].Action = json.RawMessage(`null`)
			case "outside-discard":
				rows[2].Action = json.RawMessage(`"blackhole"`)
			case "outside-ecmp-group":
				rows[2].ECMPPaths = &two
			case "custom-community-ordinary":
				rows[3].Action = nil
			case "missing-next-hop":
				rows[2].NextHop = nil
			case "wrong-next-hop":
				rows[2].NextHop = &wrongHop
			case "changed-cover":
				rows[0].Action = json.RawMessage(`"blackhole"`)
			}
			indexed, err := blackholeHonorIndex(rows)
			if err == nil {
				err = blackholeHonorRoutes(indexed)
			}
			if name == "valid" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatal("incomplete or contradictory RIB answer passed")
			}
		})
	}
}
