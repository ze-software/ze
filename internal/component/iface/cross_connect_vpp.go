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

// verifyCrossConnectVPP enforces VPP bridge STP and cross-connect
// restrictions at config verification time: VPP refuses bridge stp true,
// rejects QoS maps and class-of-service profiles on VLAN units of
// cross-connect ports (per-VLAN pipe sub-interfaces carry no QoS map table),
// and forbids bridges referencing cross-connect ports.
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
				if err := verifyCrossConnectVLANUnitVPP(port.path, &port.Units[k]); err != nil {
					return err
				}
			}
		}
	}

	if err := verifyNoBridgeOnVPPXC(cfg.Bridge, xcPorts); err != nil {
		return err
	}
	return nil
}

func verifyCrossConnectVLANUnitVPP(portPath string, unit *unitEntry) error {
	if unit.VLANID == 0 {
		return nil
	}
	fix := crossConnectVLANQoSFix(portPath, unit)
	if fix == "" {
		return nil
	}
	var unitPath, problem textbuf.Buffer
	unitPath.Str(portPath).Str(" unit ").Str(configtext.QuoteCommandWord(unit.Label))
	problem.Str(unitPath.String()).Str(": VLAN QoS maps on a cross-connect port are not supported on VPP")
	return opererr.New(
		problem.String(),
		"VPP cross-connect VLANs use per-VLAN pipe pairs, which carry no 802.1Q PCP QoS map table",
		fix,
	)
}

func crossConnectVLANQoSFix(portPath string, unit *unitEntry) string {
	var unitPath textbuf.Buffer
	unitPath.Str(portPath).Str(" unit ").Str(configtext.QuoteCommandWord(unit.Label))
	var fix textbuf.Buffer
	if unit.CoSRef.unit != "" && unit.CoSRef.unit != "none" {
		return fix.Str("delete ").Str(unitPath.String()).Str(" class-of-service").String()
	}
	if unit.CoSRef.unit == "" && unit.CoSRef.parent != "" && unit.CoSRef.parent != "none" {
		return fix.Str("delete ").Str(portPath).Str(" class-of-service").String()
	}
	if len(unit.IngressQoSMap) > 0 {
		return fix.Str("delete ").Str(unitPath.String()).Str(" ingress-qos-map").String()
	}
	if len(unit.EgressQoSMap) > 0 {
		return fix.Str("delete ").Str(unitPath.String()).Str(" egress-qos-map").String()
	}
	return ""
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
