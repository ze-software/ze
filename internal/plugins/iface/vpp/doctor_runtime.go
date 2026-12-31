// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor checks owned by internal/plugins/iface/vpp.
// Overview: doctor.go -- vppDoctorChecks installs these runtime checks.

package ifacevpp

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const fixRestartInterfacePlugin = "ze request plugin restart interface"

func ifaceVPPConnectedBackend() (*vppBackendImpl, bool) {
	backend, active := activeVPPBackend()
	if !active {
		return nil, false
	}
	if backend == nil {
		return nil, false
	}
	conn := getActiveConnector()
	if conn == nil {
		return nil, false
	}
	if !conn.IsConnected() {
		return nil, false
	}
	return backend, true
}

func treeHasConfiguredInterfaces(treeAny any) (bool, error) {
	if treeAny == nil {
		return true, nil
	}
	tree, ok := treeAny.(*config.Tree)
	if !ok {
		return false, fmt.Errorf("unexpected doctor config tree type %T", treeAny)
	}
	if tree == nil {
		return true, nil
	}
	ifaceTree := tree.GetContainer(interfaceRoot)
	if ifaceTree == nil {
		return false, nil
	}
	for _, val := range ifaceTree.ToPluginMap() {
		switch typed := val.(type) {
		case []any:
			if len(typed) > 0 {
				return true, nil
			}
		case map[string]any:
			if len(typed) > 0 {
				return true, nil
			}
		}
	}
	return false, nil
}

func checkIfaceVPPNameMap(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	backend, ok := ifaceVPPConnectedBackend()
	// refuse-by-default: guards vppDoctorChecks -- stopped or unreachable VPP is owned by doctor-vpp-unreachable / doctor-vpp-recovery
	if !ok {
		return nil
	}
	attempted, count, lastErr := backend.nameMapDoctorState()
	if !attempted {
		return nil
	}
	if lastErr != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorIfaceVPPNameMapEmpty,
			Severity: diagnostic.SeverityError,
			Message:  "VPP interface name map failed to populate: " + lastErr.Error(),
			Fix:      fixRestartInterfacePlugin,
		}}
	}
	if count == 0 {
		hasIfaces, err := treeHasConfiguredInterfaces(ctx.Tree)
		if err != nil {
			return []diagnostic.Diagnostic{{
				Code:     codeDoctorIfaceVPPNameMapEmpty,
				Severity: diagnostic.SeverityError,
				Message:  "VPP interface name map check received invalid config tree: " + err.Error(),
				Fix:      fixRestartInterfacePlugin,
			}}
		}
		if hasIfaces {
			return []diagnostic.Diagnostic{{
				Code:     codeDoctorIfaceVPPNameMapEmpty,
				Severity: diagnostic.SeverityError,
				Message:  "VPP interface name map is empty while VPP is connected",
				Fix:      fixRestartInterfacePlugin,
			}}
		}
	}
	return nil
}

func checkIfaceVPPDAD(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	backend, ok := ifaceVPPConnectedBackend()
	// refuse-by-default: guards vppDoctorChecks -- stopped or unreachable VPP is owned by doctor-vpp-unreachable / doctor-vpp-recovery
	if !ok {
		return nil
	}
	_, dadActive, step, setupErr := backend.dad.doctorStatus()
	if dadActive {
		return nil
	}
	if setupErr != nil {
		var tb textbuf.Buffer
		tb.Str("VPP IPv6 DAD (ip6_dad) setup failed")
		if step != "" {
			tb.Str(" at ").Str(step)
		}
		tb.Str(": ").Err(setupErr)
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorIfaceVPPDADInactive,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.String(),
			Fix:      fixRestartInterfacePlugin,
		}}
	}
	if backend.monitorRunning() {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorIfaceVPPDADInactive,
			Severity: diagnostic.SeverityWarning,
			Message:  "VPP IPv6 DAD (ip6_dad) monitoring is inactive",
			Fix:      fixRestartInterfacePlugin,
		}}
	}
	return nil
}
