// Design: docs/research/vpp-deployment-reference.md -- VPP IP tables and sw_interface_set_table lifecycle
// Related: instance_backend.go -- iface.TableInstanceBackend contract
// Related: fib.go -- table-mapped VPP FIB readbacks

package ifacevpp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var _ iface.TableInstanceBackend = (*vppBackendImpl)(nil)

// SetMainTableID configures the VPP table ID representing the default network
// instance (fib.vpp.table-id; 0 by default). Safe for concurrent use across
// the backend and all OpenCommitView handles.
func (b *vppBackendImpl) SetMainTableID(tableID uint32) {
	if b.backendState == nil {
		return
	}
	b.mainTableID.Store(tableID)
}

// MainTableID returns the VPP table ID mapped to the default network instance.
func (b *vppBackendImpl) MainTableID() uint32 {
	if b.backendState == nil {
		return 0
	}
	return b.mainTableID.Load()
}

func (b *vppBackendImpl) recordInterfaceTable(idx interface_types.InterfaceIndex, tableID uint32) {
	if b.backendState == nil {
		return
	}
	b.ifTablesMu.Lock()
	if b.ifTables == nil {
		b.ifTables = make(map[uint32]uint32)
	}
	if iprule.VRFTables.Contains(tableID) {
		b.ifTables[uint32(idx)] = tableID
	} else {
		delete(b.ifTables, uint32(idx))
	}
	b.ifTablesMu.Unlock()
}

// ListInstanceTables returns every IPv4 and IPv6 FIB table currently present
// in VPP via ip_table_dump.
func (b *vppBackendImpl) ListInstanceTables() ([]iface.InstanceTable, error) {
	if err := b.ensureChannel(); err != nil {
		return nil, err
	}
	tables, err := b.ipTables()
	if err != nil {
		return nil, err
	}
	out := make([]iface.InstanceTable, 0, len(tables))
	for i := range tables {
		out = append(out, iface.InstanceTable{
			TableID: tables[i].TableID,
			IsIP6:   tables[i].IsIP6,
			Name:    trimCString(tables[i].Name),
		})
	}
	return out, nil
}

// EnsureInstanceTable creates any missing IPv4 or IPv6 FIB table for tableID
// via ip_table_add_del(IsAdd: true). Refuses table 0, MainTableID, or tables
// outside iprule.VRFTables.
func (b *vppBackendImpl) EnsureInstanceTable(tableID uint32, name string) error {
	if tableID == 0 {
		return fmt.Errorf("ifacevpp: table %d is reserved for the default FIB table", tableID)
	}
	if tableID == b.MainTableID() {
		return fmt.Errorf("ifacevpp: table %d is reserved for the main FIB table", tableID)
	}
	if !iprule.VRFTables.Contains(tableID) {
		return fmt.Errorf("ifacevpp: table %d is outside instance range %d..%d",
			tableID, iprule.VRFTables.First, iprule.VRFTables.Last)
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	if err := b.ensureChannel(); err != nil {
		return err
	}
	tables, err := b.ipTables()
	if err != nil {
		return err
	}
	for _, isIP6 := range []bool{false, true} {
		present := slices.ContainsFunc(tables, func(t ip.IPTable) bool {
			return t.TableID == tableID && t.IsIP6 == isIP6
		})
		if present {
			continue
		}
		if err := b.sendIPTableAddDel(true, ip.IPTable{
			TableID: tableID,
			IsIP6:   isIP6,
			Name:    vppTableName(name, tableID),
		}); err != nil {
			return err
		}
	}
	return nil
}

// vppFIBSourceName is the VPP FIB source owned by the fib-vpp plugin.
const vppFIBSourceName = "ze-fib-vpp"

// DeleteInstanceTable flushes Ze-owned FIB routes (ze-fib-vpp, ze-wireguard)
// in tableID and then removes both IPv4 and IPv6 FIB tables when present via
// ip_table_add_del(IsAdd: false). Flushing before delete prevents VPP from
// leaving locked entries in a freed fib_table that later crash fib_entry_contribute_ip_forwarding
// during fib-vpp's stale-route sweep. Refuses table 0, MainTableID, or tables
// outside iprule.VRFTables.
func (b *vppBackendImpl) DeleteInstanceTable(tableID uint32) error {
	if tableID == 0 {
		return fmt.Errorf("ifacevpp: cannot delete reserved default FIB table %d", tableID)
	}
	if tableID == b.MainTableID() {
		return fmt.Errorf("ifacevpp: cannot delete reserved main FIB table %d", tableID)
	}
	if !iprule.VRFTables.Contains(tableID) {
		return fmt.Errorf("ifacevpp: table %d is outside instance range %d..%d",
			tableID, iprule.VRFTables.First, iprule.VRFTables.Last)
	}
	b.opMu.Lock()
	defer b.opMu.Unlock()
	if err := b.ensureChannel(); err != nil {
		return err
	}
	tables, err := b.ipTables()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(tables, func(t ip.IPTable) bool { return t.TableID == tableID }) {
		return nil
	}
	sources, wgSource, hasWG, err := b.zeFIBSourceIDs()
	if err != nil {
		return err
	}
	for i := range tables {
		if tables[i].TableID != tableID {
			continue
		}
		if err := b.flushInstanceTableRoutes(tables[i], sources, wgSource, hasWG); err != nil {
			return err
		}
	}
	for i := range tables {
		if tables[i].TableID != tableID {
			continue
		}
		if err := b.sendIPTableAddDel(false, ip.IPTable{
			TableID: tables[i].TableID,
			IsIP6:   tables[i].IsIP6,
			Name:    tables[i].Name,
		}); err != nil {
			return err
		}
	}
	return nil
}

// zeFIBSourceIDs dumps VPP FIB sources and returns the source IDs owned by Ze
// (ze-fib-vpp and ze-wireguard), plus the wireguard source ID when present.
func (b *vppBackendImpl) zeFIBSourceIDs() (sources []uint8, wgSource uint8, hasWG bool, err error) {
	dump := b.ch.SendMultiRequest(&fib.FibSourceDump{})
	// Bounded by VPP: the dump ends with its last-reply marker.
	for {
		details := &fib.FibSourceDetails{}
		last, recvErr := dump.ReceiveReply(details)
		if recvErr != nil {
			if tunnelPluginAbsent(recvErr) {
				return nil, 0, false, nil
			}
			if errors.Is(recvErr, api.UNIMPLEMENTED) {
				return nil, 0, false, nil
			}
			return nil, 0, false, fmt.Errorf("ifacevpp: FibSourceDump: %w", recvErr)
		}
		if last {
			return sources, wgSource, hasWG, nil
		}
		switch trimCString(details.Src.Name) {
		case vppFIBSourceName:
			sources = append(sources, details.Src.ID)
		case wireguardSourceName:
			sources = append(sources, details.Src.ID)
			wgSource = details.Src.ID
			hasWG = true
		}
	}
}

// flushInstanceTableRoutes removes all routes installed by Ze FIB sources in
// table before IPTableAddDel deletes it so VPP destroys an empty fib_table.
func (b *vppBackendImpl) flushInstanceTableRoutes(table ip.IPTable, sources []uint8, wgSource uint8, hasWG bool) error {
	for _, srcID := range sources {
		var prefixes []ip_types.Prefix
		dump := b.ch.SendMultiRequest(&ip.IPRouteV2Dump{Table: table, Src: srcID})
		noFib := false
		// Bounded by VPP: the dump ends with its last-reply marker.
		for {
			details := &ip.IPRouteV2Details{}
			last, err := dump.ReceiveReply(details)
			if err != nil {
				if errors.Is(err, api.NO_SUCH_FIB) {
					noFib = true
					break
				}
				return fmt.Errorf("ifacevpp: IPRouteV2Dump(table=%d, ip6=%v, src=%d): %w",
					table.TableID, table.IsIP6, srcID, err)
			}
			if last {
				break
			}
			if details.Route.TableID == table.TableID {
				prefixes = append(prefixes, details.Route.Prefix)
			}
		}
		if noFib {
			continue
		}
		for _, prefix := range prefixes {
			req := &ip.IPRouteAddDelV2{
				IsAdd: false,
				Route: ip.IPRouteV2{
					TableID: table.TableID,
					Prefix:  prefix,
					Src:     srcID,
				},
			}
			reply := &ip.IPRouteAddDelV2Reply{}
			err := b.ch.SendRequest(req).ReceiveReply(reply)
			if err == nil {
				err = api.RetvalToVPPApiError(reply.Retval)
			}
			if err != nil {
				if errors.Is(err, api.NO_SUCH_FIB) {
					continue
				}
				if errors.Is(err, api.NO_SUCH_ENTRY) {
					continue
				}
				return fmt.Errorf("ifacevpp: flush route in table %d (src=%d): %w", table.TableID, srcID, err)
			}
		}
		if len(prefixes) > 0 && hasWG && srcID == wgSource && b.backendState != nil {
			b.wgRoutes.mu.Lock()
			b.wgRoutes.read = false
			b.wgRoutes.mu.Unlock()
		}
	}
	return nil
}

func (b *vppBackendImpl) sendIPTableAddDel(isAdd bool, table ip.IPTable) error {
	req := &ip.IPTableAddDel{IsAdd: isAdd, Table: table}
	reply := &ip.IPTableAddDelReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: IPTableAddDel(table=%d, ip6=%v, add=%v): %w",
			table.TableID, table.IsIP6, isAdd, err)
	}
	if vppErr := api.RetvalToVPPApiError(reply.Retval); vppErr != nil {
		return fmt.Errorf("ifacevpp: IPTableAddDel(table=%d, ip6=%v, add=%v): %w",
			table.TableID, table.IsIP6, isAdd, vppErr)
	}
	return nil
}

func vppTableName(name string, tableID uint32) string {
	if name == "" {
		var buf textbuf.Buffer
		buf.Str("vrf-").Uint32(tableID)
		return buf.String()
	}
	if len(name) > 63 {
		return name[:63]
	}
	return name
}

// ListInterfaceTableBindings returns the IPv4 and IPv6 table IDs bound to each
// live VPP interface (excluding local0).
func (b *vppBackendImpl) ListInterfaceTableBindings() ([]iface.InterfaceTableBinding, error) {
	details, err := b.dumpAllInterfaces()
	if err != nil {
		return nil, err
	}
	pipeParents, _, err := b.pipeMapsForDetails(details)
	if err != nil {
		return nil, fmt.Errorf("read pipes for table bindings: %w", err)
	}
	out := make([]iface.InterfaceTableBinding, 0, len(details))
	for i := range details {
		idx := details[i].SwIfIndex
		if idx == 0 {
			continue
		}
		if pipeParents[idx] {
			continue
		}
		if isDormantXCPeerTag(details[i].Tag) {
			continue
		}
		osName := trimCString(details[i].InterfaceName)
		if osName == "local0" {
			continue
		}
		name, ok := b.names.lookupName(uint32(idx))
		if !ok || name == "" {
			b.learnLateNative(&details[i], osName)
			name = osName
		}
		t4, err := b.tableOf(idx, false)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: get IPv4 table for %q: %w", name, err)
		}
		t6, err := b.tableOf(idx, true)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: get IPv6 table for %q: %w", name, err)
		}
		if t4 == t6 {
			b.recordInterfaceTable(idx, t4)
		}
		out = append(out, iface.InterfaceTableBinding{
			Name:   name,
			OsName: osName,
			Table4: t4,
			Table6: t6,
		})
	}
	return out, nil
}

// SetInterfaceTable binds both IPv4 and IPv6 of ifaceName to tableID via
// sw_interface_set_table. When either AF changes tables while holding IP
// addresses, it removes those addresses (globals before link-local) and
// WireGuard peer routes first, calls sw_interface_set_table, and re-installs
// them afterward so VPP never returns VNET_API_ERROR_ADDRESS_FOUND_FOR_INTERFACE.
func (b *vppBackendImpl) SetInterfaceTable(ifaceName string, tableID uint32) error {
	b.opMu.Lock()
	defer b.opMu.Unlock()
	idx, _, err := b.resolveVerifiedLocked(ifaceName)
	if err != nil {
		return err
	}
	cur4, err := b.tableOf(idx, false)
	if err != nil {
		return fmt.Errorf("ifacevpp: read IPv4 table of %q: %w", ifaceName, err)
	}
	cur6, err := b.tableOf(idx, true)
	if err != nil {
		return fmt.Errorf("ifacevpp: read IPv6 table of %q: %w", ifaceName, err)
	}
	change4 := cur4 != tableID
	change6 := cur6 != tableID
	if !change4 && !change6 {
		b.recordInterfaceTable(idx, tableID)
		return nil
	}

	if tableID != 0 {
		tables, err := b.ipTables()
		if err != nil {
			return err
		}
		if change4 && !hasTableFamily(tables, tableID, false) {
			return fmt.Errorf("ifacevpp: SetInterfaceTable(%q, %d): IPv4 %w", ifaceName, tableID, api.NO_SUCH_FIB)
		}
		if change6 && !hasTableFamily(tables, tableID, true) {
			return fmt.Errorf("ifacevpp: SetInterfaceTable(%q, %d): IPv6 %w", ifaceName, tableID, api.NO_SUCH_FIB)
		}
	}

	b.addressMu.Lock()
	defer b.addressMu.Unlock()

	existing, err := b.addressesOf(idx)
	if err != nil {
		return fmt.Errorf("ifacevpp: read addresses of %q before rebind: %w", ifaceName, err)
	}
	var globals, linkLocals []netip.Prefix
	for _, p := range existing {
		is6 := p.Addr().Is6()
		if is6 && !change6 {
			continue
		}
		if !is6 && !change4 {
			continue
		}
		if p.Addr().IsLinkLocalUnicast() {
			linkLocals = append(linkLocals, p)
		} else {
			globals = append(globals, p)
		}
	}
	removalOrder := slices.Concat(globals, linkLocals)
	removed := make([]netip.Prefix, 0, len(removalOrder))
	restoreRemoved := func() error {
		_, err := b.restoreRebindAddresses(idx, removed)
		return err
	}
	for _, p := range removalOrder {
		if err := b.withdrawAddressRoutes(ifaceName, idx, p); err != nil {
			return errors.Join(err, restoreRemoved())
		}
		if err := b.sendAddress("SetInterfaceTable-remove", idx, p, false); err != nil {
			if errors.Is(err, api.ADDRESS_NOT_FOUND_FOR_INTERFACE) {
				b.dad.clearAddr(idx, p.Addr())
				continue
			}
			return errors.Join(err, restoreRemoved())
		}
		b.dad.clearAddr(idx, p.Addr())
		removed = append(removed, p)
	}

	if change4 {
		if err := b.sendSetInterfaceTable(ifaceName, idx, false, tableID); err != nil {
			return errors.Join(err, restoreRemoved())
		}
	}
	if change6 {
		if err := b.sendSetInterfaceTable(ifaceName, idx, true, tableID); err != nil {
			var revertErr error
			if change4 {
				revertErr = b.sendSetInterfaceTable(ifaceName, idx, false, cur4)
			}
			return errors.Join(err, revertErr, restoreRemoved())
		}
	}

	b.recordInterfaceTable(idx, tableID)
	readded, readdErr := b.restoreRebindAddresses(idx, removed)
	if readdErr != nil {
		return errors.Join(readdErr, b.revertRebindTable(ifaceName, idx, change4, cur4, change6, cur6, removed, readded))
	}
	if wgErr := b.settleWireguardRoutes(ifaceName, idx); wgErr != nil {
		return wgErr
	}
	for _, p := range removed {
		oldTable := cur4
		if p.Addr().Is6() {
			oldTable = cur6
		}
		b.emitAddressWithTable(false, ifaceName, idx, p, oldTable)
		b.emitAddressWithTable(true, ifaceName, idx, p, tableID)
	}
	return nil
}

func hasTableFamily(tables []ip.IPTable, tableID uint32, isIP6 bool) bool {
	return slices.ContainsFunc(tables, func(t ip.IPTable) bool {
		return t.TableID == tableID && t.IsIP6 == isIP6
	})
}

func (b *vppBackendImpl) sendSetInterfaceTable(ifaceName string, idx interface_types.InterfaceIndex, isIP6 bool, tableID uint32) error {
	req := &interfaces.SwInterfaceSetTable{
		SwIfIndex: idx,
		IsIPv6:    isIP6,
		VrfID:     tableID,
	}
	reply := &interfaces.SwInterfaceSetTableReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return fmt.Errorf("ifacevpp: SwInterfaceSetTable(%q, ip6=%v, table=%d): %w", ifaceName, isIP6, tableID, err)
	}
	if vppErr := api.RetvalToVPPApiError(reply.Retval); vppErr != nil {
		return fmt.Errorf("ifacevpp: SwInterfaceSetTable(%q, ip6=%v, table=%d): %w", ifaceName, isIP6, tableID, vppErr)
	}
	return nil
}

// restoreRebindAddresses installs link-local prefixes first and then globals,
// returning the subset of prefixes that were newly added alongside any failure.
func (b *vppBackendImpl) restoreRebindAddresses(idx interface_types.InterfaceIndex, removed []netip.Prefix) ([]netip.Prefix, error) {
	var first, rest []netip.Prefix
	for _, p := range removed {
		if p.Addr().IsLinkLocalUnicast() {
			first = append(first, p)
		} else {
			rest = append(rest, p)
		}
	}
	ordered := slices.Concat(first, rest)
	added := make([]netip.Prefix, 0, len(ordered))
	var errs []error
	for _, p := range ordered {
		addr := p.Addr().Unmap()
		preMarked := false
		if b.dad.active() && shouldTrackDAD(addr) {
			b.dad.markTentative(idx, addr)
			preMarked = true
		}
		if err := b.sendAddress("SetInterfaceTable-readd", idx, p, true); err != nil {
			if errors.Is(err, api.DUPLICATE_IF_ADDRESS) {
				continue
			}
			if preMarked {
				b.dad.clearAddr(idx, addr)
			}
			errs = append(errs, err)
			continue
		}
		added = append(added, p)
	}
	return added, errors.Join(errs...)
}

// revertRebindTable rolls back partial post-rebind address additions, restores
// the interface's previous VPP IPv4/IPv6 table bindings, and re-adds removed
// addresses into their original tables.
func (b *vppBackendImpl) revertRebindTable(
	ifaceName string,
	idx interface_types.InterfaceIndex,
	change4 bool, cur4 uint32,
	change6 bool, cur6 uint32,
	removed, readded []netip.Prefix,
) error {
	var errs []error
	for _, p := range slices.Backward(readded) {
		if err := b.sendAddress("SetInterfaceTable-revert-remove", idx, p, false); err != nil &&
			!errors.Is(err, api.ADDRESS_NOT_FOUND_FOR_INTERFACE) {
			errs = append(errs, err)
		} else {
			b.dad.clearAddr(idx, p.Addr())
		}
	}
	if change6 {
		if err := b.sendSetInterfaceTable(ifaceName, idx, true, cur6); err != nil {
			errs = append(errs, err)
		}
	}
	if change4 {
		if err := b.sendSetInterfaceTable(ifaceName, idx, false, cur4); err != nil {
			errs = append(errs, err)
		}
	}
	if cur4 == cur6 {
		b.recordInterfaceTable(idx, cur4)
	} else {
		b.recordInterfaceTable(idx, 0)
	}
	if _, restoreErr := b.restoreRebindAddresses(idx, removed); restoreErr != nil {
		errs = append(errs, restoreErr)
	}
	if wgErr := b.settleWireguardRoutes(ifaceName, idx); wgErr != nil {
		errs = append(errs, wgErr)
	}
	return errors.Join(errs...)
}

// TableCreatorIn wraps DeviceCreator so each newly created VPP interface is
// bound to the VPP table selected by tableOf (falling back to mainTableID when
// tableOf is nil or returns 0) immediately after creation, before any address
// is installed.
func (b *vppBackendImpl) TableCreatorIn(mainTableID uint32, tableOf func(device string) uint32) iface.DeviceCreator {
	return &vppTableCreator{
		b:           b,
		mainTableID: mainTableID,
		tableOf:     tableOf,
	}
}

type vppTableCreator struct {
	b           *vppBackendImpl
	mainTableID uint32
	tableOf     func(device string) uint32
}

var _ iface.DeviceCreator = (*vppTableCreator)(nil)

func (c *vppTableCreator) targetTable(name string) uint32 {
	if c.tableOf != nil {
		if tableID := c.tableOf(name); tableID != 0 {
			return tableID
		}
	}
	return c.mainTableID
}

func (c *vppTableCreator) bindCreated(name string) error {
	tableID := c.targetTable(name)
	c.b.opMu.Lock()
	idx, _, err := c.b.resolveVerifiedLocked(name)
	if err != nil {
		c.b.opMu.Unlock()
		return errors.Join(err, c.b.DeleteInterface(name))
	}
	if tableID != 0 {
		if err := c.b.sendSetInterfaceTable(name, idx, false, tableID); err != nil {
			c.b.opMu.Unlock()
			return errors.Join(err, c.b.DeleteInterface(name))
		}
		if err := c.b.sendSetInterfaceTable(name, idx, true, tableID); err != nil {
			c.b.opMu.Unlock()
			return errors.Join(err, c.b.DeleteInterface(name))
		}
	}
	c.b.recordInterfaceTable(idx, tableID)
	c.b.opMu.Unlock()
	return nil
}

func (c *vppTableCreator) CreateDummy(name string) error {
	if err := c.b.CreateDummy(name); err != nil {
		return err
	}
	return c.bindCreated(name)
}

func (c *vppTableCreator) CreateVeth(name, peerName string) error {
	if err := c.b.CreateVeth(name, peerName); err != nil {
		return err
	}
	if err := c.bindCreated(name); err != nil {
		return err
	}
	if err := c.bindCreated(peerName); err != nil {
		return err
	}
	return nil
}

func (c *vppTableCreator) CreateBridge(name string) error {
	if err := c.b.CreateBridge(name); err != nil {
		return err
	}
	return c.bindCreated(name)
}

func (c *vppTableCreator) CreateVLAN(spec iface.VLANSpec) error {
	if err := c.b.CreateVLAN(spec); err != nil {
		return err
	}
	var vlanName textbuf.Buffer
	vlanName.Str(spec.Parent).Byte('.').Int(int64(spec.VLANID))
	return c.bindCreated(vlanName.String())
}

func (c *vppTableCreator) CreateTunnel(spec iface.TunnelSpec) error {
	if err := c.b.CreateTunnel(spec); err != nil {
		return err
	}
	return c.bindCreated(spec.Name)
}

// CreateWireguardDevice delegates without binding a VRF yet: VPP WireGuard
// interfaces are created later in ConfigureWireguardDevice, after which
// placeInterfaces binds the interface before addresses are added.
func (c *vppTableCreator) CreateWireguardDevice(name string) error {
	return c.b.CreateWireguardDevice(name)
}

func (c *vppTableCreator) CreateXFRM(spec iface.XFRMSpec) error {
	return c.b.CreateXFRM(spec)
}

func (c *vppTableCreator) CreateBond(spec iface.BondSpec) error {
	if err := c.b.CreateBond(spec); err != nil {
		return err
	}
	return c.bindCreated(spec.Name)
}
