// Design: docs/architecture/traffic/fw-7b-backend-hardening.md -- VPP-operation seam for unit tests
// Related: ops_linux.go -- govppOps, the production adapter for this interface
// Related: timeout_linux.go -- newGovppOps, the one place a govppOps is built
// Related: backend_linux.go -- Apply / applyWithOps, the consumers

//go:build linux

package trafficvpp

import (
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/policer"
)

// vppOps is the narrow VPP-call surface that trafficvpp's Apply path
// depends on. Extracted as an interface so unit tests can substitute a
// scripted fake (`fakeOps`) without a running VPP daemon. The production
// path uses the `govppOps` adapter in `ops_linux.go`, which is built by
// `newGovppOps` in `timeout_linux.go` so the reply deadline is always bound.
//
// The policer operations distinguish creation from updates:
//   - dumpInterfaces: SwInterfaceDump -> name->swIfIndex map
//   - dumpPolicers:   PolicerDump -> names (the reply has no index)
//   - policerRead:    PolicerDumpV2 at one index -> name-checked configuration
//   - policerAddDel:  PolicerAddDel create, returns VPP-assigned index
//   - policerUpdate:  PolicerUpdate at a confirmed index
//   - policerDelete:  PolicerDel(PolicerIndex) after a name check at that index
//   - deleteByName:   PolicerAddDel(IsAdd=false, Name) for startup cleanup
//   - policerOutput:  PolicerOutput(Name, SwIfIndex, Apply=true|false)
//
// Extending the interface is cheap: add a method, implement on the
// production adapter, stub on fakeOps. Keeping it narrow makes
// regressions obvious.
//
// The classify* methods program the VPP classify + policer-classify pipeline
// the protocol and dscp filters use: a packet is policed by the policer its
// session names.
type vppOps interface {
	dumpInterfaces() (map[string]interface_types.InterfaceIndex, error)
	dumpPolicers() ([]string, error)
	policerRead(name string, index uint32) (policer.PolicerAddDel, bool, error)
	policerUpdate(index uint32, req *policer.PolicerAddDel) error
	policerAddDel(req *policer.PolicerAddDel) (uint32, error)
	// policerDelete answers NO_SUCH_ENTRY, and deletes nothing, when the index
	// does not hold the policer of that name.
	policerDelete(name string, index uint32) error
	policerDeleteByName(name string) error
	policerOutput(name string, swIfIndex interface_types.InterfaceIndex, apply bool) error
	// policerOutputRelease leaves an interface with no output policer when Ze
	// does not know what is bound there. name MUST be a policer VPP holds.
	policerOutputRelease(name string, swIfIndex interface_types.InterfaceIndex) error

	// ipOffset answers where the IP header starts in the frames an interface
	// receives, and false when it carries no Ethernet frames.
	ipOffset(swIfIndex interface_types.InterfaceIndex) (uint8, bool, error)
	// steerTables answers the classify tables this backend wrote sessions in,
	// those of an earlier Ze process included.
	steerTables() ([]uint32, error)

	// classifyAddDelTable creates (isAdd=true, tableIdx=^uint32(0)) or removes
	// a classify table with the given mask and skip_n_vectors. nextTableIdx is
	// the table a miss falls through to (^uint32(0) = end of chain); it lets
	// the multi-class steering path chain distinct-mask tables. Returns the
	// VPP-assigned table index on create.
	classifyAddDelTable(tableIdx uint32, mask []byte, skipNVectors, nextTableIdx uint32, isAdd bool) (uint32, error)
	// classifyAddDelSession adds/removes a session in tableIdx. hitNextIndex
	// is the policer index a matching packet is steered to on the
	// policer-classify arc.
	classifyAddDelSession(tableIdx, hitNextIndex uint32, match []byte, isAdd bool) error
	// classifyBind puts the ip4/ip6 classify tables in the policer-classify
	// slots of an interface, and answers false when another table holds a slot.
	// classifyUnbind takes them out, and answers whether a slot held one.
	// A table index of ^uint32(0) means "no table for this family".
	classifyBind(swIfIndex interface_types.InterfaceIndex, ip4Table, ip6Table uint32) (bool, error)
	classifyUnbind(swIfIndex interface_types.InterfaceIndex, ip4Table, ip6Table uint32) (bool, error)
}
