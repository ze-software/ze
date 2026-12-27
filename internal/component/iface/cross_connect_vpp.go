// Design: docs/features/interfaces.md -- VPP cross-connect Option A verify refusals
// Related: register.go -- parseAndVerifyIfaceSections calls verifyCrossConnectVPP
// Related: register_kind_cross_connect.go -- crossConnect and port definitions

package iface

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// verifyCrossConnectVPP enforces VPP bridge STP and Option A cross-connect
// restrictions at config verification time: VPP refuses bridge stp true,
// rejects 802.1Q VLAN units on cross-connect ports, and forbids bridges on
// cross-connect ports.
func verifyCrossConnectVPP(cfg *ifaceConfig) error {
	if cfg == nil {
		return nil
	}
	if cfg.Backend != vppBackendName {
		return nil
	}
	if err := verifyBridgeSTPVPP(cfg.Bridge); err != nil {
		return err
	}
	if len(cfg.CrossConnect) == 0 {
		return nil
	}

	xcPorts := make(map[string]string, 2*len(cfg.CrossConnect))
	for i := range cfg.CrossConnect {
		entry := &cfg.CrossConnect[i]
		for j := range entry.Ports {
			port := &entry.Ports[j]
			xcPorts[port.Name] = port.path
			for k := range port.Units {
				unit := &port.Units[k]
				if unit.VLANID == 0 {
					continue
				}
				var unitPath textbuf.Buffer
				unitPath.Str(port.path).Str(" unit ").Str(configtext.QuoteCommandWord(unit.Label))
				pathStr := unitPath.String()
				var problem, fix textbuf.Buffer
				problem.Str(pathStr).Str(": VLAN sub-interfaces on a cross-connect port are not supported on VPP")
				fix.Str("delete ").Str(pathStr).Str(" vlan-id")
				return opererr.New(
					problem.String(),
					"VPP pipe cross-connects carry untagged traffic only and reject 802.1Q VLAN sub-interfaces",
					fix.String(),
				)
			}
		}
	}

	if err := verifyNoBridgeOnVPPXC(cfg.Bridge, xcPorts); err != nil {
		return err
	}
	return nil
}

func verifyBridgeSTPVPP(bridges []bridgeEntry) error {
	for i := range bridges {
		if !bridges[i].STP {
			continue
		}
		var brPath, problem, fix textbuf.Buffer
		brPath.Str(configRootInterface).Byte(' ').Str(TypeBridge).Byte(' ').Str(configtext.QuoteCommandWord(bridges[i].Name))
		brPathStr := brPath.String()
		problem.Str(brPathStr).Str(": bridge STP is not supported on VPP")
		fix.Str("delete ").Str(brPathStr).Str(" stp")
		return opererr.New(
			problem.String(),
			"VPP bridge domains do not run IEEE 802.1D spanning tree",
			fix.String(),
		)
	}
	return nil
}

func verifyNoBridgeOnVPPXC(bridges []bridgeEntry, xcPorts map[string]string) error {
	if len(bridges) == 0 {
		return nil
	}
	sorted := make([]*bridgeEntry, len(bridges))
	for i := range bridges {
		sorted[i] = &bridges[i]
	}
	slices.SortFunc(sorted, func(a, b *bridgeEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	for _, br := range sorted {
		for _, member := range br.Members {
			if !memberUsesCrossConnectPort(member, xcPorts) {
				continue
			}
			var bridgePath, problem, fix textbuf.Buffer
			quotedMember := configtext.QuoteCommandWord(member)
			bridgePath.Str(configRootInterface).Byte(' ').Str(TypeBridge).Byte(' ').Str(configtext.QuoteCommandWord(br.Name))
			bridgePathStr := bridgePath.String()
			problem.Str(bridgePathStr).Str(": bridge member ").Str(quotedMember).
				Str(" is a cross-connect port, which cannot join a bridge on VPP")
			fix.Str("delete ").Str(bridgePathStr).Str(" member ").Str(quotedMember)
			return opererr.New(
				problem.String(),
				"VPP cross-connects use untagged pipe pairs between two network instances without bridge domains",
				fix.String(),
			)
		}
	}
	return nil
}

func memberUsesCrossConnectPort(member string, xcPorts map[string]string) bool {
	if _, ok := xcPorts[member]; ok {
		return true
	}
	base, _, hasDot := strings.Cut(member, ".")
	if !hasDot {
		return false
	}
	_, ok := xcPorts[base]
	return ok
}
