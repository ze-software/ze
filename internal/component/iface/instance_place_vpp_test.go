// Design: docs/architecture/iface/management.md -- VPP named network instance table lifecycle and placement

package iface

import (
	"cmp"
	"maps"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// vppTableFakeBackend extends fakeBackend with an in-memory TableInstanceBackend
// enforcing VPP's ADDRESS_FOUND_FOR_INTERFACE and NO_SUCH_FIB constraints as well
// as recording ordered operations.
type vppTableFakeBackend struct {
	*fakeBackend
	mainTableID uint32
	tables4     map[uint32]string
	tables6     map[uint32]string
	ifTable4    map[string]uint32
	ifTable6    map[string]uint32
	vethPeers   map[string]string
	nextIdx     int
	ops         []string
	failOn      map[string]error
}

var _ TableInstanceBackend = (*vppTableFakeBackend)(nil)

func newVPPTableFakeBackend() *vppTableFakeBackend {
	return &vppTableFakeBackend{
		fakeBackend: &fakeBackend{ifaces: map[string]fakeIface{}},
		tables4:     map[uint32]string{0: "ipv4-VRF:0"},
		tables6:     map[uint32]string{0: "ipv6-VRF:0"},
		ifTable4:    map[string]uint32{},
		ifTable6:    map[string]uint32{},
		vethPeers:   map[string]string{},
		nextIdx:     10,
		failOn:      map[string]error{},
	}
}

func (v *vppTableFakeBackend) SetMainTableID(tableID uint32) {
	v.mainTableID = tableID
}

func (v *vppTableFakeBackend) MainTableID() uint32 {
	return v.mainTableID
}

func (v *vppTableFakeBackend) ListInstanceTables() ([]InstanceTable, error) {
	if err := v.failOn["list-tables"]; err != nil {
		return nil, err
	}
	var out []InstanceTable
	for _, id := range slices.Sorted(maps.Keys(v.tables4)) {
		out = append(out, InstanceTable{TableID: id, IsIP6: false, Name: v.tables4[id]})
	}
	for _, id := range slices.Sorted(maps.Keys(v.tables6)) {
		out = append(out, InstanceTable{TableID: id, IsIP6: true, Name: v.tables6[id]})
	}
	return out, nil
}

func (v *vppTableFakeBackend) EnsureInstanceTable(tableID uint32, name string) error {
	if err := v.failOn["ensure-table"]; err != nil {
		return err
	}
	v.ops = append(v.ops, "ensure-table:"+name)
	v.tables4[tableID] = name
	v.tables6[tableID] = name
	return nil
}

func (v *vppTableFakeBackend) DeleteInstanceTable(tableID uint32) error {
	if err := v.failOn["delete-table"]; err != nil {
		return err
	}
	// Refuse deleting a table while any live interface still references it,
	// matching real VPP reference-counting expectations.
	for name, t4 := range v.ifTable4 {
		if t4 == tableID {
			return &fakeRefError{msg: "table still in use by v4 interface " + name}
		}
	}
	for name, t6 := range v.ifTable6 {
		if t6 == tableID {
			return &fakeRefError{msg: "table still in use by v6 interface " + name}
		}
	}
	v.ops = append(v.ops, "delete-table")
	delete(v.tables4, tableID)
	delete(v.tables6, tableID)
	return nil
}

type fakeRefError struct{ msg string }

func (e *fakeRefError) Error() string { return e.msg }

func (v *vppTableFakeBackend) ListInterfaceTableBindings() ([]InterfaceTableBinding, error) {
	if err := v.failOn["list-bindings"]; err != nil {
		return nil, err
	}
	infos, err := v.ListInterfaces()
	if err != nil {
		return nil, err
	}
	out := make([]InterfaceTableBinding, 0, len(infos))
	for i := range infos {
		out = append(out, InterfaceTableBinding{
			Name:   infos[i].Name,
			OsName: infos[i].OsName,
			Table4: v.ifTable4[infos[i].Name],
			Table6: v.ifTable6[infos[i].Name],
		})
	}
	slices.SortFunc(out, func(a, b InterfaceTableBinding) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (v *vppTableFakeBackend) SetInterfaceTable(ifaceName string, tableID uint32) error {
	if err := v.failOn["set-table:"+ifaceName]; err != nil {
		return err
	}
	if _, ok4 := v.tables4[tableID]; !ok4 {
		return &fakeRefError{msg: "no IPv4 FIB table"}
	}
	if _, ok6 := v.tables6[tableID]; !ok6 {
		return &fakeRefError{msg: "no IPv6 FIB table"}
	}
	// Simulate VPP VNET_API_ERROR_ADDRESS_IN_USE (-105) when moving an interface
	// holding non-link-local prefixes into a table where another interface
	// already holds an overlapping subnet in that address family.
	if err := v.checkTableAddressOverlap(ifaceName, tableID); err != nil {
		return err
	}
	v.ifTable4[ifaceName] = tableID
	v.ifTable6[ifaceName] = tableID
	v.ops = append(v.ops, "set-table:"+ifaceName)
	return nil
}

func (v *vppTableFakeBackend) checkTableAddressOverlap(ifaceName string, targetTable uint32) error {
	myPrefixes := parsedNonLinkLocalPrefixes(v.addrs[ifaceName])
	if len(myPrefixes) == 0 {
		return nil
	}
	for other, cidrs := range v.addrs {
		if other == ifaceName {
			continue
		}
		for _, op := range parsedNonLinkLocalPrefixes(cidrs) {
			if op.Addr().Is6() {
				if v.ifTable6[other] != targetTable {
					continue
				}
			} else if v.ifTable4[other] != targetTable {
				continue
			}
			for _, mp := range myPrefixes {
				if mp.Addr().Is6() == op.Addr().Is6() && mp.Masked().Overlaps(op.Masked()) {
					return &fakeRefError{msg: "SetInterfaceTable-readd: VPPApiError: Address in use (-105)"}
				}
			}
		}
	}
	return nil
}

func parsedNonLinkLocalPrefixes(cidrs []string) []netip.Prefix {
	var out []netip.Prefix
	for _, c := range cidrs {
		p, err := netip.ParsePrefix(c)
		if err != nil || p.Addr().IsLinkLocalUnicast() {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (v *vppTableFakeBackend) TableCreatorIn(mainTableID uint32, tableOf func(string) uint32) DeviceCreator {
	return &vppFakeTableCreator{v: v, mainTableID: mainTableID, tableOf: tableOf}
}

type vppFakeTableCreator struct {
	v           *vppTableFakeBackend
	mainTableID uint32
	tableOf     func(string) uint32
}

func (c *vppFakeTableCreator) bind(name string) error {
	target := c.mainTableID
	if c.tableOf != nil {
		if t := c.tableOf(name); t != 0 {
			target = t
		}
	}
	if err := c.v.SetInterfaceTable(name, target); err != nil {
		_ = c.v.DeleteInterface(name)
		return err
	}
	return nil
}

func (c *vppFakeTableCreator) CreateDummy(name string) error {
	if err := c.v.CreateDummy(name); err != nil {
		return err
	}
	return c.bind(name)
}
func (c *vppFakeTableCreator) CreateVeth(name, peerName string) error {
	c.v.nextIdx += 2
	idx0 := c.v.nextIdx - 1
	idx1 := c.v.nextIdx
	c.v.ifaces[name] = fakeIface{name: name, linkType: TypeVeth, index: idx0, peerIndex: idx1}
	c.v.ifaces[peerName] = fakeIface{name: peerName, linkType: TypeVeth, index: idx1, peerIndex: idx0}
	c.v.vethPeers[name] = peerName
	c.v.vethPeers[peerName] = name
	if err := c.bind(name); err != nil {
		_ = c.v.DeleteInterface(name)
		return err
	}
	if err := c.bind(peerName); err != nil {
		_ = c.v.DeleteInterface(name)
		return err
	}
	return nil
}

func (v *vppTableFakeBackend) DeleteInterface(name string) error {
	if peer, ok := v.vethPeers[name]; ok {
		delete(v.vethPeers, name)
		delete(v.vethPeers, peer)
		delete(v.ifTable4, peer)
		delete(v.ifTable6, peer)
		_ = v.fakeBackend.DeleteInterface(peer)
	}
	delete(v.ifTable4, name)
	delete(v.ifTable6, name)
	return v.fakeBackend.DeleteInterface(name)
}
func (c *vppFakeTableCreator) CreateBridge(name string) error {
	return c.v.CreateBridge(name)
}
func (c *vppFakeTableCreator) CreateVLAN(spec VLANSpec) error {
	if err := c.v.CreateVLAN(spec); err != nil {
		return err
	}
	var tb textbuf.Buffer
	tb.Str(spec.Parent).Byte('.').Int(int64(spec.VLANID))
	return c.bind(tb.String())
}
func (c *vppFakeTableCreator) CreateTunnel(spec TunnelSpec) error {
	if err := c.v.CreateTunnel(spec); err != nil {
		return err
	}
	return c.bind(spec.Name)
}
func (c *vppFakeTableCreator) CreateWireguardDevice(name string) error {
	return c.v.CreateWireguardDevice(name)
}
func (c *vppFakeTableCreator) CreateXFRM(spec XFRMSpec) error {
	return c.v.CreateXFRM(spec)
}
func (c *vppFakeTableCreator) CreateBond(spec BondSpec) error {
	if err := c.v.CreateBond(spec); err != nil {
		return err
	}
	return c.bind(spec.Name)
}

// VALIDATES: spec-vrf Phase A: refuseInstanceBackend permits named instances
// on backend vpp when no backend switch occurs in the same commit, and parses
// fib.vpp.table-id into VPPMainTableID.
// PREVENTS: spurious refusal of valid VPP VRFs or silent loss of fib.vpp.table-id.
func TestVPPRefuseInstanceBackendAndMainTableParsing(t *testing.T) {
	sections := []sdk.ConfigSection{
		{Root: configRootInterface, Data: `{"interface":{"backend":"vpp","dummy":{"dum0":{}}}}`},
		{Root: networkinstance.ConfigRoot, Data: `{"network":{"instance":{"red":{"table":"1001","interface":["dum0"]}}}}`},
		{Root: "fib/vpp", Data: `{"fib":{"vpp":{"table-id":100}}}`},
	}
	cfg, err := parseResolvedIfaceSections(sections)
	require.NoError(t, err)
	assert.Equal(t, vppBackendName, cfg.Backend)
	assert.Equal(t, uint32(100), cfg.VPPMainTableID)

	assert.NoError(t, cfg.refuseInstanceBackend(nil))
	assert.NoError(t, cfg.refuseInstanceBackend(&ifaceConfig{Backend: vppBackendName}))

	err = cfg.refuseInstanceBackend(&ifaceConfig{Backend: defaultBackendName})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "also changes the interface backend")
}

// VALIDATES: spec-vrf Phase A (AC-1, AC-2, AC-3, AC-4): placeInterfaces
// on TableInstanceBackend creates IPv4+IPv6 VPP tables, skips Linux-only
// rules/VRFs, binds existing/new interfaces before addresses, detaches before
// deleting retired tables, reconciles via lostInstance, and rolls back cleanly.
// PREVENTS: VPP falling back to instancesUnsupported or deleting tables while
// interfaces remain attached.
func TestVPPTableInstancePlacementLifecycleAndRebind(t *testing.T) {
	tb := newVPPTableFakeBackend()
	tb.ifaces["eth0"] = fakeIface{name: "eth0", index: 2, linkType: zeTypeEthernet, state: LinkStateUp}
	tb.ifTable4["eth0"] = 0
	tb.ifTable6["eth0"] = 0

	redReg, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"eth0", "dum0"}},
	})
	require.NoError(t, err)
	cfg1 := &ifaceConfig{
		Backend: vppBackendName,
		Ethernet: []ifaceEntry{
			{Name: "eth0", Units: []unitEntry{{Label: "0", Addresses: []string{"192.0.2.1/24"}}}},
		},
		Dummy: []ifaceEntry{
			{Name: "dum0", Units: []unitEntry{{Label: "0", Addresses: []string{"198.51.100.1/24"}}}},
		},
		Instances: redReg,
	}

	// Step 1: Boot apply creates tables 1001 (v4+v6), binds eth0 -> 1001,
	// creates dum0 via TableCreatorIn bound to 1001 before address add.
	errs, deferred := applyConfigPass(cfg1, nil, tb)
	require.False(t, deferred)
	require.Empty(t, errs)
	assert.Equal(t, "red", tb.tables4[1001])
	assert.Equal(t, "red", tb.tables6[1001])
	assert.Equal(t, uint32(1001), tb.ifTable4["eth0"])
	assert.Equal(t, uint32(1001), tb.ifTable6["eth0"])
	assert.Equal(t, uint32(1001), tb.ifTable4["dum0"])
	assert.Equal(t, uint32(1001), tb.ifTable6["dum0"])
	assert.Contains(t, tb.addrs["eth0"], "192.0.2.1/24")
	assert.Contains(t, tb.addrs["dum0"], "198.51.100.1/24")

	// lostInstance is false when both tables exist; true if IPv6 table disappears.
	lost, err := cfg1.lostInstance(tb)
	require.NoError(t, err)
	assert.False(t, lost)
	delete(tb.tables6, 1001)
	lost, err = cfg1.lostInstance(tb)
	require.NoError(t, err)
	assert.True(t, lost)
	tb.tables6[1001] = "red"

	// Step 2: Move dum0 -> blue (1002), retire red -> eth0 returns to main (0)
	// before table 1001 is deleted.
	blueReg, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "blue", TableID: 1002, Interfaces: []string{"dum0"}},
	})
	require.NoError(t, err)
	cfg2 := &ifaceConfig{
		Backend:   vppBackendName,
		Ethernet:  cfg1.Ethernet,
		Dummy:     cfg1.Dummy,
		Instances: blueReg,
	}

	tb.ops = nil
	errs, deferred = applyConfigPass(cfg2, cfg1, tb)
	require.False(t, deferred)
	require.Empty(t, errs)
	assert.Equal(t, uint32(0), tb.ifTable4["eth0"])
	assert.Equal(t, uint32(0), tb.ifTable6["eth0"])
	assert.Equal(t, uint32(1002), tb.ifTable4["dum0"])
	assert.Equal(t, uint32(1002), tb.ifTable6["dum0"])
	_, redExists := tb.tables4[1001]
	assert.False(t, redExists, "retired table 1001 must be deleted after eth0 detached")

	// Verify detach preceded table deletion in operation log.
	detachIdx := slices.Index(tb.ops, "set-table:eth0")
	delIdx := slices.Index(tb.ops, "delete-table")
	require.True(t, detachIdx >= 0 && delIdx > detachIdx, "expected set-table:eth0 before delete-table, ops=%v", tb.ops)

	// Step 3: Rollback of failed placement restores deleted tables before
	// rebinding interfaces back to them.
	tb.failOn["set-table:dum0"] = &fakeRefError{msg: "injected failure"}
	journal := sdk.NewJournal()
	_, err = placeInterfaces(cfg1, cfg2, tb, journal)
	require.Error(t, err)
	delete(tb.failOn, "set-table:dum0")
	assert.Equal(t, uint32(0), tb.ifTable4["eth0"])
	assert.Equal(t, uint32(1002), tb.ifTable4["dum0"])
	_, redStillGone := tb.tables4[1001]
	assert.False(t, redStillGone)
}

// VALIDATES: spec-vrf Phase B (AC-3): a newly created WireGuard interface in a
// named network instance is bound to its VPP table after ConfigureWireguardDevice
// and before any interface address is applied.
func TestVPPNewWireguardBindsTableAfterConfigure(t *testing.T) {
	tb := newVPPTableFakeBackend()
	redReg, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"wg0"}},
	})
	require.NoError(t, err)
	cfg := &ifaceConfig{
		Backend: vppBackendName,
		Wireguard: []wireguardEntry{
			{
				Name: "wg0",
				Spec: WireguardSpec{Name: "wg0", ListenPort: 51820},
				Units: []unitEntry{{
					Label:     "0",
					Addresses: []string{"10.50.0.1/30"},
				}},
			},
		},
		Instances: redReg,
	}

	errs, deferred := applyConfigPass(cfg, nil, tb)
	require.False(t, deferred)
	require.Empty(t, errs)
	assert.Equal(t, uint32(1001), tb.ifTable4["wg0"])
	assert.Equal(t, uint32(1001), tb.ifTable6["wg0"])
	assert.Contains(t, tb.addrs["wg0"], "10.50.0.1/30")
	assert.Contains(t, tb.ops, "set-table:wg0")
}

// VALIDATES: spec-vrf (Phase 4 live VPP bugfix): placeTableInstances clears
// stale addresses on unconfigured interfaces leaving VRFs BEFORE calling
// SetInterfaceTable so retiring two interfaces holding overlapping subnets
// (e.g. a deleted pipe cross-connect) into MainTableID does not trigger -105
// ADDRESS_IN_USE, and rolls back cleanly across all steps.
// PREVENTS: Phase 4 boot/reload failure with SetInterfaceTable-readd (-105).
func TestVPPTableInstancePlacementClearsStaleOverlappingAddressesBeforeDetach(t *testing.T) {
	setup := func() *vppTableFakeBackend {
		tb := newVPPTableFakeBackend()
		tb.tables4[7] = "main-7"
		tb.tables6[7] = "main-7"
		tb.tables4[1001] = "red"
		tb.tables6[1001] = "red"
		tb.tables4[1002] = "blue"
		tb.tables6[1002] = "blue"

		tb.ifaces["eth0"] = fakeIface{name: "eth0", index: 2, linkType: zeTypeEthernet, state: LinkStateUp}
		tb.ifaces["eth1"] = fakeIface{name: "eth1", index: 3, linkType: zeTypeEthernet, state: LinkStateUp}
		tb.ifaces["xc-a"] = fakeIface{name: "xc-a", index: 4, linkType: TypeVeth, state: LinkStateUp}
		tb.ifaces["xc-b"] = fakeIface{name: "xc-b", index: 5, linkType: TypeVeth, state: LinkStateUp}

		tb.ifTable4["eth0"], tb.ifTable6["eth0"] = 1001, 1001
		tb.ifTable4["eth1"], tb.ifTable6["eth1"] = 1002, 1002
		tb.ifTable4["xc-a"], tb.ifTable6["xc-a"] = 1001, 1001
		tb.ifTable4["xc-b"], tb.ifTable6["xc-b"] = 1002, 1002

		tb.addrs = map[string][]string{
			"eth0": {"198.18.10.2/24"},
			"eth1": {"198.18.20.2/24"},
			"xc-a": {"10.254.0.1/30"},
			"xc-b": {"10.254.0.2/30"},
		}
		return tb
	}

	redOnlyReg, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: "red", TableID: 1001},
	})
	require.NoError(t, err)
	cfg := &ifaceConfig{
		Backend:        vppBackendName,
		VPPMainTableID: 7,
		Ethernet: []ifaceEntry{
			{Name: "eth0", Units: []unitEntry{{Label: "0", Addresses: []string{"198.18.10.2/24"}}}},
		},
		Instances: redOnlyReg,
	}

	// Boot/restart apply with previous == nil: clears stale addresses on eth1,
	// xc-a, and xc-b BEFORE moving them into table 7 while preserving eth0's
	// configured address across its move into table 7.
	tb := setup()
	errs, deferred := applyConfigPass(cfg, nil, tb)
	require.False(t, deferred)
	require.Empty(t, errs)

	assert.Equal(t, uint32(7), tb.ifTable4["eth0"])
	assert.Equal(t, uint32(7), tb.ifTable4["eth1"])
	assert.Equal(t, uint32(7), tb.ifTable4["xc-a"])
	assert.Equal(t, uint32(7), tb.ifTable4["xc-b"])
	assert.Equal(t, []string{"198.18.10.2/24"}, tb.addrs["eth0"])
	assert.Empty(t, tb.addrs["eth1"])
	assert.Empty(t, tb.addrs["xc-a"])
	assert.Empty(t, tb.addrs["xc-b"])
	_, blueExists := tb.tables4[1002]
	assert.False(t, blueExists)

	// Failure during retired-table deletion rolls back cleanly: moves xc-a back
	// to 1001 and xc-b back to 1002 BEFORE re-adding their overlapping addresses.
	rb := setup()
	rb.failOn["delete-table"] = &fakeRefError{msg: "injected delete failure"}
	journal := sdk.NewJournal()
	_, placeErr := placeInterfaces(cfg, nil, rb, journal)
	require.Error(t, placeErr)
	assert.Equal(t, uint32(1001), rb.ifTable4["eth0"])
	assert.Equal(t, uint32(1002), rb.ifTable4["eth1"])
	assert.Equal(t, uint32(1001), rb.ifTable4["xc-a"])
	assert.Equal(t, uint32(1002), rb.ifTable4["xc-b"])
	assert.Equal(t, []string{"10.254.0.1/30"}, rb.addrs["xc-a"])
	assert.Equal(t, []string{"10.254.0.2/30"}, rb.addrs["xc-b"])
	assert.Equal(t, []string{"198.18.20.2/24"}, rb.addrs["eth1"])
}

// VALIDATES: spec-vrf (Phase 4): fresh apply with non-zero VPPMainTableID binds
// kept default-instance VPP interfaces from table 0 into VPPMainTableID, and
// reloading VPPMainTableID back to 0 returns them to table 0 even when no named
// network instances remain configured.
// PREVENTS: default-instance interfaces staying stranded in VPP table 0 when
// fib.vpp.table-id is configured at boot.
func TestVPPTableInstancePlacementBindsDefaultInterfacesToNonZeroMainTableID(t *testing.T) {
	tb := newVPPTableFakeBackend()
	tb.tables4[7] = "main-7"
	tb.tables6[7] = "main-7"
	tb.ifaces["eth0"] = fakeIface{name: "eth0", index: 2, linkType: zeTypeEthernet, state: LinkStateUp}
	tb.ifTable4["eth0"] = 0
	tb.ifTable6["eth0"] = 0

	cfgMain7 := &ifaceConfig{
		Backend:        vppBackendName,
		VPPMainTableID: 7,
		Ethernet: []ifaceEntry{
			{Name: "eth0", Units: []unitEntry{{Label: "0", Addresses: []string{"198.18.77.1/24"}}}},
		},
	}
	errs, deferred := applyConfigPass(cfgMain7, nil, tb)
	require.False(t, deferred)
	require.Empty(t, errs)
	assert.Equal(t, uint32(7), tb.ifTable4["eth0"])
	assert.Equal(t, uint32(7), tb.ifTable6["eth0"])
	assert.Equal(t, []string{"198.18.77.1/24"}, tb.addrs["eth0"])

	cfgMain0 := &ifaceConfig{
		Backend:        vppBackendName,
		VPPMainTableID: 0,
		Ethernet:       cfgMain7.Ethernet,
	}
	errs, deferred = applyConfigPass(cfgMain0, cfgMain7, tb)
	require.False(t, deferred)
	require.Empty(t, errs)
	assert.Equal(t, uint32(0), tb.ifTable4["eth0"])
	assert.Equal(t, uint32(0), tb.ifTable6["eth0"])
}
