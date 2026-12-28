// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- VPP-operation seam for unit tests

//go:build linux

package firewallvpp

import (
	"net/netip"

	"go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/acl_types"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/nat44_ed"
	"go.fd.io/govpp/binapi/nat_types"
	"go.fd.io/govpp/binapi/policer"
)

// vppOps is the narrow VPP-call surface that firewallvpp's Apply path
// depends on. Extracted as an interface so unit tests can substitute a
// scripted fake without a running VPP daemon. The production path uses
// the govppOps adapter in backend_linux.go.
type vppOps interface {
	dumpInterfaces() ([]vppInterface, error)
	interfaceIPv4Addrs(swIfIndex interface_types.InterfaceIndex) ([]netip.Addr, error)
	aclAddReplace(req *acl.ACLAddReplace) (uint32, error)
	aclDel(aclIndex uint32) error
	aclDump() ([]aclDumpEntry, error)
	aclInterfaceListDump(swIfIndex interface_types.InterfaceIndex) (ifaceACLList, error)
	aclInterfaceSetACLList(swIfIndex interface_types.InterfaceIndex, nInput uint8, acls []uint32) error

	nat44RunningConfig() (nat44Config, error)
	nat44Enable() error
	nat44Disable() error
	nat44SetForwarding(enable bool) error
	nat44AddressDump() ([]natPoolAddr, error)
	nat44AddDelAddressRange(first, last ip_types.IP4Address, vrfID uint32, isAdd bool) error
	nat44InterfaceAddrDump() ([]interface_types.InterfaceIndex, error)
	nat44AddDelInterfaceAddr(swIfIndex interface_types.InterfaceIndex, isAdd bool) error
	nat44AddDelStaticMapping(m natStaticMapping) error
	nat44StaticMappingDump() ([]natStaticMapping, error)
	nat44InterfaceFeatureDump() ([]natIfaceFeature, error)
	nat44OutputInterfaceDump() ([]interface_types.InterfaceIndex, error)
	nat44AddDelOutputInterface(swIfIndex interface_types.InterfaceIndex, isAdd bool) error
	nat44AddDelInterfaceFeature(swIfIndex interface_types.InterfaceIndex, isInside bool, isAdd bool) error
	nat44EdAddDelVrfTable(tableVrfID uint32, isAdd bool) error
	nat44EdAddDelVrfRoute(tableVrfID, vrfID uint32, isAdd bool) error
	nat44EdVrfTablesDump() ([]natVRFTableEntry, error)

	// ipOffsets answers the octet of the packet buffer the IP header starts at,
	// for each interface where Ze knows it. An interface it leaves out can have
	// no limit (ipHeaderOffset).
	ipOffsets() (map[interface_types.InterfaceIndex]uint8, error)
	// natInterfaces answers the interfaces with NAT44, whoever turned it on, and
	// switchedInterfaces those in a bridge domain or a cross-connect.
	natInterfaces() (map[interface_types.InterfaceIndex]bool, error)
	switchedInterfaces() (map[interface_types.InterfaceIndex]bool, error)

	// dumpPolicers answers names alone: VPP's reply has no index.
	dumpPolicers() ([]string, error)
	// policerAt answers the configuration at index, its name included, and false
	// when no policer is there.
	policerAt(index uint32) (policer.PolicerAddDel, bool, error)
	// policerCreate refuses a name VPP already holds. policerUpdate changes one.
	policerCreate(want *policer.PolicerAddDel) (uint32, error)
	policerUpdate(index uint32, want *policer.PolicerAddDel) error
	policerDel(index uint32) error
	policerDeleteByName(name string) error

	// heldLimits answers the classify tables of Ze's rate limits, those that no
	// chain uses included.
	heldLimits() ([]heldLimitTable, error)
	// classifyAddTable creates a table whose misses go on to next, or past the
	// policers when next is noTable. classifySetNext changes next in one step, so
	// a packet takes the old way or the new one.
	classifyAddTable(mask []byte, next uint32) (uint32, error)
	classifySetNext(table, next uint32) error
	classifyDelTable(table uint32) error
	classifyAddSession(table uint32, match []byte, policerIndex uint32) error

	// policerClassifyBind answers false when another table holds the slot of
	// the interface, and policerClassifyUnbind when this table does not.
	policerClassifyBind(swIfIndex interface_types.InterfaceIndex, table uint32) (bool, error)
	policerClassifyUnbind(swIfIndex interface_types.InterfaceIndex, table uint32) (bool, error)
}

// vppInterface holds one interface returned by SwInterfaceDump.
type vppInterface struct {
	Index interface_types.InterfaceIndex
	Name  string
	Tag   string
}

// nat44Config holds the running NAT44-ED plugin configuration from VPP.
type nat44Config struct {
	enabled      bool
	forwarding   bool
	flags        nat44_ed.Nat44ConfigFlags
	insideVrf    uint32
	outsideVrf   uint32
	pluginAbsent bool
}

// natIfaceFeature holds one entry returned by Nat44InterfaceDump.
type natIfaceFeature struct {
	SwIfIndex interface_types.InterfaceIndex
	Flags     nat_types.NatConfigFlags
}

// heldLimitTable is one classify table of Ze's rate limits as VPP holds it.
type heldLimitTable struct {
	index uint32
	next  uint32

	// root says that this is the table bound to the interfaces whose IP header
	// starts at ipOffset.
	root     bool
	ipOffset uint8

	// policers holds the policer of each session. A root has none.
	policers []uint32
}

// classifyTable is one classify table of any owner as VPP holds it.
type classifyTable struct {
	index    uint32
	next     uint32
	mask     []byte
	sessions int

	// policers holds the policer of each session that has Ze's tag.
	policers []uint32
}

// ifaceACLList holds the current ACL binding for one interface as
// returned by ACLInterfaceListDump.
type ifaceACLList struct {
	nInput uint8
	acls   []uint32
}

// aclDumpEntry holds one ACL's metadata from a dump.
type aclDumpEntry struct {
	Index uint32
	Tag   string
	Rules []acl_types.ACLRule
}

// natPoolAddr holds one NAT44-ED pool IPv4 entry returned by Nat44AddressDump.
type natPoolAddr struct {
	Addr  netip.Addr
	VrfID uint32
}

// natVRFTableEntry holds one NAT44-ED inter-VRF table entry returned by
// Nat44EdVrfTablesDump or Nat44EdVrfTablesV2Dump.
type natVRFTableEntry struct {
	TableVrfID uint32
	VrfIDs     []uint32
}

// natStaticMapping holds one NAT44-ED static mapping for add/del/dump.
type natStaticMapping struct {
	IsAdd             bool
	Flags             nat_types.NatConfigFlags
	Tag               string
	Protocol          uint8
	LocalAddr         ip_types.IP4Address
	LocalPort         uint16
	ExternalAddr      ip_types.IP4Address
	ExternalPort      uint16
	ExternalSwIfIndex interface_types.InterfaceIndex
	VrfID             uint32
}
