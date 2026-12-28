// Design: docs/research/vpp-deployment-reference.md -- VPP VRF table lifecycle, live rebind, and FIB readbacks

package ifacevpp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

type vrfMockChannel struct {
	routeChannel
	tables      map[vrfTableKey]ip.IPTable
	fibSources  []fib.FibSource
	ifTables    map[vrfIfKey]uint32
	ifAddrs     map[interface_types.InterfaceIndex][]netip.Prefix
	addrAddErr  map[vrfAddrAddKey]api.VPPApiError
	setTableErr api.VPPApiError
	rpcSeq      []string
}

type vrfAddrAddKey struct {
	swIfIndex interface_types.InterfaceIndex
	tableID   uint32
	prefix    netip.Prefix
}

type vrfTableKey struct {
	tableID uint32
	isIP6   bool
}

type vrfIfKey struct {
	swIfIndex interface_types.InterfaceIndex
	isIP6     bool
}

func newVRFMockChannel() *vrfMockChannel {
	return &vrfMockChannel{
		tables: map[vrfTableKey]ip.IPTable{
			{tableID: 0, isIP6: false}: {TableID: 0, IsIP6: false, Name: "ipv4-VRF:0"},
			{tableID: 0, isIP6: true}:  {TableID: 0, IsIP6: true, Name: "ipv6-VRF:0"},
		},
		ifTables: map[vrfIfKey]uint32{},
		ifAddrs:  map[interface_types.InterfaceIndex][]netip.Prefix{},
	}
}

func (c *vrfMockChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.lastRequest = msg
	c.allRequests = append(c.allRequests, msg)
	switch m := msg.(type) {
	case *ip.IPTableAddDel:
		c.rpcSeq = append(c.rpcSeq, "ip_table_add_del")
		k := vrfTableKey{tableID: m.Table.TableID, isIP6: m.Table.IsIP6}
		var retval int32
		if m.IsAdd {
			c.tables[k] = m.Table
		} else {
			if _, ok := c.tables[k]; !ok {
				retval = int32(api.NO_SUCH_FIB)
			}
			delete(c.tables, k)
		}
		return &vrfReqCtx{reply: &ip.IPTableAddDelReply{Retval: retval}}
	case *interfaces.SwInterfaceGetTable:
		return &vrfReqCtx{reply: &interfaces.SwInterfaceGetTableReply{
			VrfID: c.ifTables[vrfIfKey{swIfIndex: m.SwIfIndex, isIP6: m.IsIPv6}],
		}}
	case *interfaces.SwInterfaceSetTable:
		c.rpcSeq = append(c.rpcSeq, "sw_interface_set_table")
		if c.setTableErr != 0 {
			return &vrfReqCtx{reply: &interfaces.SwInterfaceSetTableReply{Retval: int32(c.setTableErr)}}
		}
		// Enforce real VPP constraints: ADDRESS_FOUND_FOR_INTERFACE and NO_SUCH_FIB.
		for _, p := range c.ifAddrs[m.SwIfIndex] {
			if p.Addr().Is6() == m.IsIPv6 {
				return &vrfReqCtx{reply: &interfaces.SwInterfaceSetTableReply{Retval: int32(api.ADDRESS_FOUND_FOR_INTERFACE)}}
			}
		}
		if _, exists := c.tables[vrfTableKey{tableID: m.VrfID, isIP6: m.IsIPv6}]; !exists {
			return &vrfReqCtx{reply: &interfaces.SwInterfaceSetTableReply{Retval: int32(api.NO_SUCH_FIB)}}
		}
		c.ifTables[vrfIfKey{swIfIndex: m.SwIfIndex, isIP6: m.IsIPv6}] = m.VrfID
		return &vrfReqCtx{reply: &interfaces.SwInterfaceSetTableReply{}}
	case *interfaces.SwInterfaceAddDelAddress:
		addr, _ := vppAddrToNetip(m.Prefix.Address)
		pfx := netip.PrefixFrom(addr, int(m.Prefix.Len))
		switch {
		case m.IsAdd:
			c.rpcSeq = append(c.rpcSeq, "addr_add")
			tbl := c.ifTables[vrfIfKey{swIfIndex: m.SwIfIndex, isIP6: pfx.Addr().Is6()}]
			if code := c.addrAddErr[vrfAddrAddKey{swIfIndex: m.SwIfIndex, tableID: tbl, prefix: pfx}]; code != 0 {
				return &vrfReqCtx{reply: &interfaces.SwInterfaceAddDelAddressReply{Retval: int32(code)}}
			}
			c.ifAddrs[m.SwIfIndex] = append(c.ifAddrs[m.SwIfIndex], pfx)
		case m.DelAll:
			c.rpcSeq = append(c.rpcSeq, "addr_del_all")
			delete(c.ifAddrs, m.SwIfIndex)
		default:
			c.rpcSeq = append(c.rpcSeq, "addr_del")
			filtered := c.ifAddrs[m.SwIfIndex][:0]
			for _, cur := range c.ifAddrs[m.SwIfIndex] {
				if cur != pfx {
					filtered = append(filtered, cur)
				}
			}
			c.ifAddrs[m.SwIfIndex] = filtered
		}
		return &vrfReqCtx{reply: &interfaces.SwInterfaceAddDelAddressReply{}}
	case *ip.IPRouteAddDelV2:
		c.rpcSeq = append(c.rpcSeq, "ip_route_del")
		var retval int32
		if !m.IsAdd {
			tableID := m.Route.TableID
			src := m.Route.Src
			isIP6 := m.Route.Prefix.Address.Af == 1
			switch {
			case !vrfHasTable(c.tables, tableID, isIP6):
				retval = int32(api.NO_SUCH_FIB)
			case isIP6:
				c.v6Details = slices.DeleteFunc(c.v6Details, func(d ip.IPRouteV2Details) bool {
					return d.Route.TableID == tableID && d.Route.Src == src && d.Route.Prefix == m.Route.Prefix
				})
			default:
				c.v4Details = slices.DeleteFunc(c.v4Details, func(d ip.IPRouteV2Details) bool {
					return d.Route.TableID == tableID && d.Route.Src == src && d.Route.Prefix == m.Route.Prefix
				})
			}
		}
		return &vrfReqCtx{reply: &ip.IPRouteAddDelV2Reply{Retval: retval}}
	default:
		return c.routeChannel.SendRequest(msg)
	}
}

func vrfHasTable(tables map[vrfTableKey]ip.IPTable, tableID uint32, isIP6 bool) bool {
	_, ok := tables[vrfTableKey{tableID: tableID, isIP6: isIP6}]
	return ok
}

func (c *vrfMockChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	switch m := msg.(type) {
	case *fib.FibSourceDump:
		var out []fib.FibSourceDetails
		for _, src := range c.fibSources {
			out = append(out, fib.FibSourceDetails{Src: src})
		}
		return &vrfFibSourceMultiCtx{items: out}
	case *ip.IPTableDump:
		var out []ip.IPTableDetails
		for _, t := range c.tables {
			out = append(out, ip.IPTableDetails{Table: t})
		}
		return &vrfTableMultiCtx{items: out}
	case *interfaces.SwInterfaceDump:
		return swDetailsReply(m.SwIfIndex, c.swDetails...)
	case *ip.IPAddressDump:
		var out []ip.IPAddressDetails
		for _, p := range c.ifAddrs[m.SwIfIndex] {
			if p.Addr().Is6() != m.IsIPv6 {
				continue
			}
			out = append(out, ip.IPAddressDetails{
				SwIfIndex: m.SwIfIndex,
				Prefix:    toAddressWithPrefix(p),
			})
		}
		return &vrfAddrMultiCtx{items: out}
	case *ip.IPRouteV2Dump:
		var out []ip.IPRouteV2Details
		list := c.v4Details
		if m.Table.IsIP6 {
			list = c.v6Details
		}
		for _, d := range list {
			if d.Route.TableID == m.Table.TableID && (m.Src == 0 || d.Route.Src == m.Src) {
				out = append(out, d)
			}
		}
		return &routeMultiCtx{ch: &c.routeChannel, details: out}
	default:
		return c.routeChannel.SendMultiRequest(msg)
	}
}

type vrfReqCtx struct{ reply api.Message }

func (r *vrfReqCtx) ReceiveReply(msg api.Message) error {
	switch dst := msg.(type) {
	case *ip.IPTableAddDelReply:
		rep, ok := r.reply.(*ip.IPTableAddDelReply)
		if !ok {
			return fmt.Errorf("unexpected reply %T", r.reply)
		}
		*dst = *rep
	case *interfaces.SwInterfaceGetTableReply:
		rep, ok := r.reply.(*interfaces.SwInterfaceGetTableReply)
		if !ok {
			return fmt.Errorf("unexpected reply %T", r.reply)
		}
		*dst = *rep
	case *interfaces.SwInterfaceSetTableReply:
		rep, ok := r.reply.(*interfaces.SwInterfaceSetTableReply)
		if !ok {
			return fmt.Errorf("unexpected reply %T", r.reply)
		}
		*dst = *rep
	case *interfaces.SwInterfaceAddDelAddressReply:
		rep, ok := r.reply.(*interfaces.SwInterfaceAddDelAddressReply)
		if !ok {
			return fmt.Errorf("unexpected reply %T", r.reply)
		}
		*dst = *rep
	case *ip.IPRouteAddDelV2Reply:
		rep, ok := r.reply.(*ip.IPRouteAddDelV2Reply)
		if !ok {
			return fmt.Errorf("unexpected reply %T", r.reply)
		}
		*dst = *rep
	}
	return nil
}

type vrfFibSourceMultiCtx struct {
	items []fib.FibSourceDetails
	pos   int
}

func (m *vrfFibSourceMultiCtx) ReceiveReply(msg api.Message) (bool, error) {
	if m.pos >= len(m.items) {
		return true, nil
	}
	dst, ok := msg.(*fib.FibSourceDetails)
	if !ok {
		return false, fmt.Errorf("unexpected reply %T", msg)
	}
	*dst = m.items[m.pos]
	m.pos++
	return false, nil
}

type vrfTableMultiCtx struct {
	items []ip.IPTableDetails
	pos   int
}

func (m *vrfTableMultiCtx) ReceiveReply(msg api.Message) (bool, error) {
	if m.pos >= len(m.items) {
		return true, nil
	}
	dst, ok := msg.(*ip.IPTableDetails)
	if !ok {
		return false, fmt.Errorf("unexpected reply %T", msg)
	}
	*dst = m.items[m.pos]
	m.pos++
	return false, nil
}

type vrfAddrMultiCtx struct {
	items []ip.IPAddressDetails
	pos   int
}

func (m *vrfAddrMultiCtx) ReceiveReply(msg api.Message) (bool, error) {
	if m.pos >= len(m.items) {
		return true, nil
	}
	dst, ok := msg.(*ip.IPAddressDetails)
	if !ok {
		return false, fmt.Errorf("unexpected reply %T", msg)
	}
	*dst = m.items[m.pos]
	m.pos++
	return false, nil
}

// VALIDATES: spec-vrf Phase A (AC-1, AC-2): EnsureInstanceTable /
// DeleteInstanceTable manage IPv4+IPv6 VPP FIB tables while guarding reserved
// tables; SetInterfaceTable performs address-preserving live rebind (removing
// addresses before sw_interface_set_table and restoring them afterward so VPP
// never returns ADDRESS_FOUND_FOR_INTERFACE) and emits instance-scoped events.
// PREVENTS: VPP returning -114 on live VRF rebinds or emitting default-instance
// addr events for VRF interfaces.
func TestVPPTableLifecycleAndRebindOps(t *testing.T) {
	ch := newVRFMockChannel()
	ch.swDetails = []interfaces.SwInterfaceDetails{
		{SwIfIndex: 1, SupSwIfIndex: 1, InterfaceName: "xe0"},
	}
	names := newNameMap()
	names.learnNativeName(1, "xe0")
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: names}}
	b.populate.Do(func() {})

	bus := &replayEventBus{}
	var instanceAdds []string
	unsub := bus.Subscribe(ifaceevents.Namespace, ifaceevents.EventInstanceAddrAdded, func(payload any) {
		if raw, ok := payload.(string); ok {
			instanceAdds = append(instanceAdds, raw)
		}
	})
	defer unsub()
	b.mon = &monitor{b: b, eventBus: bus, addresses: map[addressKey]addrEventPayload{}, stopped: make(chan struct{})}

	// Refuses reserved tables (0, mainTableID, out of range).
	b.SetMainTableID(100)
	if err := b.EnsureInstanceTable(0, "bad0"); err == nil {
		t.Fatal("expected error creating table 0")
	}
	if err := b.EnsureInstanceTable(100, "badmain"); err == nil {
		t.Fatal("expected error creating mainTableID 100")
	}
	if err := b.DeleteInstanceTable(100); err == nil {
		t.Fatal("expected error deleting mainTableID 100")
	}
	if err := b.EnsureInstanceTable(500, "bad500"); err == nil {
		t.Fatal("expected error creating table outside 1000..1999")
	}

	// EnsureInstanceTable creates both IPv4 and IPv6 tables.
	if err := b.EnsureInstanceTable(1001, "red"); err != nil {
		t.Fatalf("EnsureInstanceTable(1001): %v", err)
	}
	tables, err := b.ListInstanceTables()
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 4 {
		t.Fatalf("expected 4 tables (0 v4/v6 + 1001 v4/v6), got %d", len(tables))
	}

	// Add IPv4 + IPv6 global + link-local addresses on xe0 before rebinding.
	p4 := netip.MustParsePrefix("192.0.2.1/24")
	p6LL := netip.MustParsePrefix("fe80::1/64")
	p6G := netip.MustParsePrefix("2001:db8::1/64")
	ch.ifAddrs[1] = []netip.Prefix{p4, p6LL, p6G}
	ch.rpcSeq = nil

	if err := b.SetInterfaceTable("xe0", 1001); err != nil {
		t.Fatalf("SetInterfaceTable with addresses failed: %v", err)
	}
	if ch.ifTables[vrfIfKey{1, false}] != 1001 || ch.ifTables[vrfIfKey{1, true}] != 1001 {
		t.Fatalf("xe0 not bound to 1001 in both AFs: %+v", ch.ifTables)
	}
	if len(ch.ifAddrs[1]) != 3 {
		t.Fatalf("expected 3 restored addresses on xe0, got %v", ch.ifAddrs[1])
	}
	// Verify all addr_del preceded sw_interface_set_table, and all addr_add followed it.
	seq := strings.Join(ch.rpcSeq, ",")
	if !strings.HasPrefix(seq, "addr_del,addr_del,addr_del,sw_interface_set_table,sw_interface_set_table,addr_add,addr_add,addr_add") {
		t.Fatalf("unexpected RPC sequence: %s", seq)
	}

	// Emitted events must include instance-addr-added with table-id=1001.
	var sawInstanceAdd int
	for _, raw := range instanceAdds {
		if strings.Contains(raw, `"table-id":1001`) {
			sawInstanceAdd++
		}
	}
	if sawInstanceAdd != 3 {
		t.Fatalf("expected 3 EventInstanceAddrAdded events with table-id 1001, got %d (%v)", sawInstanceAdd, instanceAdds)
	}

	// DeleteInstanceTable removes both AFs once unbound.
	if err := b.SetInterfaceTable("xe0", 0); err != nil {
		t.Fatal(err)
	}
	if err := b.DeleteInstanceTable(1001); err != nil {
		t.Fatal(err)
	}
	tables, _ = b.ListInstanceTables()
	if len(tables) != 2 {
		t.Fatalf("expected 2 tables left after DeleteInstanceTable, got %d", len(tables))
	}
}

// VALIDATES: spec-vrf Phase A (AC-4): ListKernelRoutes, RouteLookup, and
// AddressIsLocal map default to MainTableID and named instances to their VPP
// table ID, refusing missing instance tables instead of falling back to 0.
// PREVENTS: reading table 0 routes for named instances or non-zero main tables.
func TestVPPFIBReadbacksMappedTables(t *testing.T) {
	ch := newVRFMockChannel()
	ch.tables[vrfTableKey{tableID: 100, isIP6: false}] = ip.IPTable{TableID: 100, IsIP6: false, Name: "main-100"}
	ch.tables[vrfTableKey{tableID: 100, isIP6: true}] = ip.IPTable{TableID: 100, IsIP6: true, Name: "main-100"}
	ch.tables[vrfTableKey{tableID: 1001, isIP6: false}] = ip.IPTable{TableID: 1001, IsIP6: false, Name: "red"}
	ch.tables[vrfTableKey{tableID: 1001, isIP6: true}] = ip.IPTable{TableID: 1001, IsIP6: true, Name: "red"}
	rDef := makeIP4Route(t, "198.51.100.0/24", "", 2, 1)
	rDef.Route.TableID = 100
	rRed := makeIP4Route(t, "192.0.2.0/24", "", 2, 1)
	rRed.Route.TableID = 1001
	ch.v4Details = []ip.IPRouteV2Details{rDef, rRed}

	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})
	b.SetMainTableID(100)

	// Default instance queries fib.vpp.table-id (100).
	defRoutes, err := b.ListKernelRoutes(networkinstance.Ref{}, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(defRoutes) != 1 || defRoutes[0].Destination != "198.51.100.0/24" {
		t.Fatalf("default routes = %+v, want only table 100 route", defRoutes)
	}

	reg, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red", TableID: 1001},
		{Name: "missing", TableID: 1009},
	})
	if err != nil {
		t.Fatal(err)
	}
	redRef, _ := reg.Ref("red")
	missingRef, _ := reg.Ref("missing")

	redRoutes, err := b.ListKernelRoutes(redRef, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(redRoutes) != 1 || redRoutes[0].Destination != "192.0.2.0/24" {
		t.Fatalf("red routes = %+v, want only table 1001 route", redRoutes)
	}

	_, err = b.RouteLookup(redRef, netip.MustParseAddr("192.0.2.1"))
	if req, ok := ch.lastRequest.(*ip.IPRouteLookupV2); !ok || req.TableID != 1001 {
		t.Fatalf("RouteLookup(red) sent TableID=%d (err=%v), want 1001", req.TableID, err)
	}

	_, err = b.AddressIsLocal(redRef, netip.MustParseAddr("192.0.2.1"))
	if req, ok := ch.lastRequest.(*ip.IPRouteLookupV2); !ok || req.TableID != 1001 {
		t.Fatalf("AddressIsLocal(red) sent TableID=%d (err=%v), want 1001", req.TableID, err)
	}

	// Absent instance table refuses cleanly with opererr.
	if _, err := b.ListKernelRoutes(missingRef, "", 10); err == nil {
		t.Fatal("expected refusal when VPP lacks table 1009")
	} else if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Fatalf("expected *opererr.Error for missing instance table 1009, got %T (%v)", err, err)
	}

	// Absent non-zero default MainTableID refuses cleanly with opererr.
	b.SetMainTableID(105)
	if _, err := b.ListKernelRoutes(networkinstance.Ref{}, "", 10); err == nil {
		t.Fatal("expected refusal when VPP lacks fib.vpp.table-id table 105")
	} else if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Fatalf("expected *opererr.Error for missing main table 105, got %T (%v)", err, err)
	}
}

// VALIDATES: spec-vrf (Phase 4 live VPP bugfix): when restoring addresses after
// sw_interface_set_table fails (for example -105 ADDRESS_IN_USE),
// SetInterfaceTable reverts partial re-adds, restores both AF table bindings,
// and re-adds removed addresses into the original tables.
// PREVENTS: stranded interface table bindings or lost addresses on re-add error.
func TestVPPSetInterfaceTableRevertsOnReaddError(t *testing.T) {
	ch := newVRFMockChannel()
	ch.swDetails = []interfaces.SwInterfaceDetails{
		{SwIfIndex: 1, SupSwIfIndex: 1, InterfaceName: "xe0"},
	}
	ch.tables[vrfTableKey{tableID: 1001, isIP6: false}] = ip.IPTable{TableID: 1001, IsIP6: false, Name: "red"}
	ch.tables[vrfTableKey{tableID: 1001, isIP6: true}] = ip.IPTable{TableID: 1001, IsIP6: true, Name: "red"}

	p4 := netip.MustParsePrefix("192.0.2.1/24")
	p6LL := netip.MustParsePrefix("fe80::1/64")
	ch.ifAddrs[1] = []netip.Prefix{p4, p6LL}
	ch.addrAddErr = map[vrfAddrAddKey]api.VPPApiError{
		{swIfIndex: 1, tableID: 1001, prefix: p4}: api.ADDRESS_IN_USE,
	}

	names := newNameMap()
	names.learnNativeName(1, "xe0")
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: names}}
	b.populate.Do(func() {})

	err := b.SetInterfaceTable("xe0", 1001)
	if !errors.Is(err, api.ADDRESS_IN_USE) {
		t.Fatalf("expected error wrapping api.ADDRESS_IN_USE, got %v", err)
	}
	if ch.ifTables[vrfIfKey{1, false}] != 0 || ch.ifTables[vrfIfKey{1, true}] != 0 {
		t.Fatalf("expected xe0 reverted to table 0 in both AFs, got %+v", ch.ifTables)
	}
	if len(ch.ifAddrs[1]) != 2 {
		t.Fatalf("expected 2 addresses restored on xe0 after revert, got %v", ch.ifAddrs[1])
	}
	b.ifTablesMu.RLock()
	_, recorded := b.ifTables[1]
	b.ifTablesMu.RUnlock()
	if recorded {
		t.Fatalf("expected reverted xe0 removed from ifTables cache")
	}
}

// VALIDATES: spec-vrf (Phase 4 live VPP bugfix): DeleteInstanceTable flushes
// Ze-owned FIB source routes (ze-fib-vpp and ze-wireguard) in the retired
// table BEFORE sending ip_table_add_del(IsAdd: false) so VPP never leaves locked
// entries inside a freed fib_table that later crash fib_entry_contribute_ip_forwarding.
// PREVENTS: Phase 4 30-second VPP SIGSEGV during fib-vpp stale-route sweep.
func TestVPPDeleteInstanceTableFlushesZeRoutesBeforeDelete(t *testing.T) {
	ch := newVRFMockChannel()
	ch.fibSources = []fib.FibSource{
		{ID: 16, Priority: 0x10, Name: "ze-fib-vpp"},
		{ID: 17, Priority: 0x90, Name: "ze-wireguard"},
		{ID: 18, Priority: 0x20, Name: "other-client"},
	}
	ch.tables[vrfTableKey{tableID: 1002, isIP6: false}] = ip.IPTable{TableID: 1002, IsIP6: false, Name: "blue"}
	ch.tables[vrfTableKey{tableID: 1002, isIP6: true}] = ip.IPTable{TableID: 1002, IsIP6: true, Name: "blue"}
	ch.tables[vrfTableKey{tableID: 1001, isIP6: false}] = ip.IPTable{TableID: 1001, IsIP6: false, Name: "red"}

	rFib := makeIP4Route(t, "198.18.77.0/24", "", 2, 1)
	rFib.Route.TableID = 1002
	rFib.Route.Src = 16
	rWG := makeIP4Route(t, "198.18.83.0/25", "", 2, 1)
	rWG.Route.TableID = 1002
	rWG.Route.Src = 17
	rRed := makeIP4Route(t, "198.18.78.0/24", "", 2, 1)
	rRed.Route.TableID = 1001
	rRed.Route.Src = 16
	ch.v4Details = []ip.IPRouteV2Details{rFib, rWG, rRed}

	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})
	b.wgRoutes.read = true

	if err := b.DeleteInstanceTable(1002); err != nil {
		t.Fatalf("DeleteInstanceTable(1002): %v", err)
	}
	if len(ch.v4Details) != 1 || ch.v4Details[0].Route.TableID != 1001 {
		t.Fatalf("expected only table 1001 route preserved, got %+v", ch.v4Details)
	}
	if _, exists := ch.tables[vrfTableKey{tableID: 1002, isIP6: false}]; exists {
		t.Fatal("expected IPv4 table 1002 deleted")
	}
	if _, exists := ch.tables[vrfTableKey{tableID: 1002, isIP6: true}]; exists {
		t.Fatal("expected IPv6 table 1002 deleted")
	}
	if b.wgRoutes.read {
		t.Fatal("expected wgRoutes.read invalidated after flushing ze-wireguard route")
	}
	seq := strings.Join(ch.rpcSeq, ",")
	if seq != "ip_route_del,ip_route_del,ip_table_add_del,ip_table_add_del" {
		t.Fatalf("rpcSeq = %q, want ip_route_del x2 strictly before ip_table_add_del x2", seq)
	}
}
