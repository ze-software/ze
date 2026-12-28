// Design: docs/architecture/static-routes.md -- static route data model

package static

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

type actionType uint8

const (
	actionForward   actionType = 1
	actionBlackhole actionType = 2
	actionReject    actionType = 3
	actionLocal     actionType = 4
	actionNextTable actionType = 5
)

func (a actionType) String() string {
	switch a {
	case actionForward:
		return "forward"
	case actionBlackhole:
		return "blackhole"
	case actionReject:
		return "reject"
	case actionLocal:
		return "local"
	case actionNextTable:
		return "next-table"
	default:
		panic("BUG: static: invalid route action")
	}
}

type nextHop struct {
	Address    netip.Addr
	Interface  string
	BFDProfile string
	Weight     uint16
	// BFDEnabled reports whether this next hop opts into single-hop BFD
	// monitoring via its `bfd` presence container (`enabled` defaults to true;
	// `enabled false` suspends monitoring). Kept distinct from BFDProfile so a
	// bare `bfd { }` block with no profile opens a session using BFD defaults.
	BFDEnabled bool
	// Dynamic is set by classifyDeclared at verify when the candidate interface
	// section declares Interface as a device iface creates on demand and that
	// may be absent (iface.DeclaredDynamicNames). Such a next-hop is a waiting
	// member: never skipped, inactive until its device is up. False is the
	// undeclared answer, and keeps the resolve-or-skip path at apply. The flag
	// travels inside the route, so the pending delivery, the apply and the
	// journal's undo each carry the declared set verified with their routes, and
	// routesEqual sees a change of classification as a change of route.
	Dynamic bool
}

type staticRoute struct {
	Prefix netip.Prefix
	Table  uint32
	// TableName is the name `show rib static` answers in its table key: the
	// routing table of a NAMED-table route, or the network instance of a route
	// of one. It is empty for a main-table route (Table 0), whose name is
	// routingtable.MainTableName.
	// It names the table and installs nothing: routesEqual keys on Table, and
	// a rename that keeps the table's ID only refreshes it (applyRoutesLocked),
	// except for a route with BFD, which reapplies so its BFD session moves to
	// the new instance name.
	TableName string
	// NetworkInstance names the network instance the route is configured in. It
	// is empty for a route of the main table or of a routing table.
	NetworkInstance string
	Description     string
	Metric          uint32
	// Tag is meaningful only when HasTag is set: 0 is a real tag, and a route
	// with no tag leaf carries none (a Loc-RIB filter reading tag fails it).
	Tag    uint32
	HasTag bool
	// Distance is this route's own administrative distance, which wins over
	// `rib { distance { static } }` for this route alone. It is meaningful only
	// when HasDistance is set: 0 is a real distance, the best one.
	Distance    uint8
	HasDistance bool
	Action      actionType
	// LocalInterface is the target interface name when Action is actionLocal
	// (installed as a kernel RTN_LOCAL route inside a named routing table).
	LocalInterface string
	// NextTable is the target network instance name when Action is actionNextTable,
	// and NextTableID is its resolved kernel table ID (254 for default,
	// 1000..1999 for named instances).
	NextTable   string
	NextTableID uint32
	NextHops    []nextHop
}

// ofMainTable reports whether the route belongs to the kernel main table, which
// static spells 0. A route of a network instance does not.
func (r staticRoute) ofMainTable() bool { return r.Table == 0 }

// throughLocRIB reports whether the route is a path in the Loc-RIB of its table: a
// route of the main table or of a network instance. Other protocols can offer the
// same prefix there, so the system RIB ranks them and the FIB plugin writes the
// winner. Such a route is also offered to redistribution.
//
// A route of a named routing table is not. Only static writes routes to such a
// table, so there is nothing for an administrative distance to decide, and the
// route keeps the direct data-plane write.
func (r staticRoute) throughLocRIB() bool {
	if r.ofMainTable() {
		return true
	}
	return r.NetworkInstance != ""
}

// kernelTable answers the number of the table the route is in, as the rest of Ze
// spells it. It is never 0, which names no table there.
func (r staticRoute) kernelTable() uint32 {
	if r.ofMainTable() {
		return networkinstance.DefaultTableID
	}
	return r.Table
}
