// Design: docs/architecture/rib/unified-locrib.md -- the show rib row every producer answers with, and the views shared by all of them
// Related: query.go -- the `| limit` keys and views read from a show rib line
// Related: answer.go -- the views applied to the rows and the answers they build

// Package ribrows is the show rib row (umbrella D-3 of the show-rib spec set)
// and the `| limit` keys and views every producer of show rib rows applies:
// bare show rib in the system RIB, and each protocol's provider. The row and
// the views are declared once, so the answers of every producer agree.
package ribrows

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"strings"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/routingtable"
)

// Core holds the fourteen core keys of a show rib row, in their JSON order.
// Every key is present on every row, and a key the producer holds no value for
// is JSON null, never a zero (the null rule of the show rib row,
// docs/architecture/rib/unified-locrib.md, "Authoritative selected views").
type Core struct {
	Prefix    netip.Prefix  `json:"prefix"`
	Family    family.Family `json:"family"`
	Protocol  string        `json:"protocol"`
	Selected  bool          `json:"selected"`
	NextHop   Address       `json:"next-hop"`
	Interface Text          `json:"interface"`
	Distance  Distance      `json:"distance"`
	Metric    uint64        `json:"metric"`
	// Age is null on every producer today: none keeps a per-path age.
	Age Absent `json:"age"`
	// Table is the routing table's name as the configuration spells it. It is
	// null for a route in a table that has a number and no name, whose row
	// carries that number in attributes.table-id, and for a route in no table,
	// such as a BMP station's, whose row carries no number.
	Table Text `json:"table"`
	// RouteType is the OSPF path type, the field a rib import filter matches.
	RouteType    Text        `json:"route-type"`
	Hidden       bool        `json:"hidden"`
	HiddenReason Text        `json:"hidden-reason"`
	ECMPPaths    MemberCount `json:"ecmp-paths"`
	// TableID is the number `| limit table-id` compares, and is no key of the
	// row. A producer sets it for a table other than main. It can leave it 0
	// for a row whose Table names the main table (tableIDOf).
	TableID uint32 `json:"-"`
}

// tableIDOf answers the number of the table a row sits in, or 0 for a row that
// sits in none.
func tableIDOf(row *Core) uint32 {
	if row.TableID != 0 {
		return row.TableID
	}
	if row.Table == routingtable.MainTableName {
		return networkinstance.DefaultTableID
	}
	return 0
}

// CoreColumns is the fourteen core keys of a show rib row, in their JSON
// order, read from Core's json tags. Every producer of show rib rows (bare
// show rib in the system RIB, and the hidden command of each protocol
// provider) declares these as the columns of its answer, so the declaration
// follows the row: a key added to Core reaches every producer's declaration
// with no edit there. It returns a new slice on each call.
func CoreColumns() []string {
	core := reflect.TypeFor[Core]()
	columns := make([]string, 0, core.NumField())
	for field := range core.Fields() {
		key, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if key == "-" {
			continue
		}
		if key == "" {
			panic("BUG: ribrows: Core field " + field.Name + " carries no json key")
		}
		columns = append(columns, key)
	}
	return columns
}

// Row is one show rib row: one path, or one equal-cost next hop of a path.
// Its core keys come first and the producer's own fields last, under
// attributes, as the type A the producer declares. Core declares no method,
// so its keys are encoded as the row's own.
type Row[A any] struct {
	Core
	Attributes A `json:"attributes"`
}

// jsonNull is the JSON spelling of a core key a row holds no value for.
var jsonNull = []byte("null")

// Address is a row's address: null for the invalid address, such as the next
// hop of a connected path.
type Address netip.Addr

// MarshalJSON writes the address, or null for the invalid address.
func (a Address) MarshalJSON() ([]byte, error) {
	addr := netip.Addr(a)
	if !addr.IsValid() {
		return jsonNull, nil
	}
	quoted := append(make([]byte, 0, 48), '"')
	return append(addr.AppendTo(quoted), '"'), nil
}

// Text is a row's text: null for the empty string, which no interface name,
// table name, OSPF route type or chain name is.
type Text string

// MarshalJSON writes the text, or null for the empty string.
func (t Text) MarshalJSON() ([]byte, error) {
	if t == "" {
		return jsonNull, nil
	}
	return json.Marshal(string(t))
}

// MemberCount is a row's ecmp-paths: the member count of its equal-cost
// group, at least 2, or null on a row of a single path. Zero is the guard for
// "no group": no group has zero members.
type MemberCount int

// MarshalJSON writes the count, or null for a row in no equal-cost group.
func (c MemberCount) MarshalJSON() ([]byte, error) {
	if c == 0 {
		return jsonNull, nil
	}
	return json.Marshal(int(c))
}

// Distance is a row's administrative distance: the distance the producer
// ranks the path at, or null where it ranks it at none of its own, as on a
// protocol provider's row, which the Loc-RIB ranks at the distance configured
// for the protocol. The zero Distance is that null, and DistanceOf makes every
// other, zero included.
type Distance struct {
	value uint8
	known bool
}

// DistanceOf is the distance d.
func DistanceOf(d uint8) Distance {
	return Distance{value: d, known: true}
}

// MarshalJSON writes the distance, or null for a row with none.
func (d Distance) MarshalJSON() ([]byte, error) {
	if !d.known {
		return jsonNull, nil
	}
	return json.Marshal(d.value)
}

// Absent is a core key no row of the producer holds a value for.
type Absent struct{}

// MarshalJSON writes null.
func (Absent) MarshalJSON() ([]byte, error) { return jsonNull, nil }
