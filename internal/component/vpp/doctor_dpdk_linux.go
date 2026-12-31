//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- ze doctor check for the
// DPDK bind sequence this component runs before it starts VPP.
// Overview: dpdk.go -- DPDKBinder, the apply path that loads the same modules and
// binds the same PCI devices
// Related: register_linux.go -- the init() that installs the registration below
//
// The check lived in internal/component/doctor and the runner reached it by
// writing its name out. BindAll loads vfioModules and binds each configured
// PCI address under sysfsDevDir, so the readiness question is this package's
// (ai/patterns/registration.md, "Doctor Check Registry"): it uses the binder's
// module declarations and original-state capture for those devices.

package vpp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// These read-only boundaries let tests supply the module list, PCI presence,
// VPP running state, and original state of one host. No binding or restoration
// runs here.
var (
	dpdkLoadedModules = kernelcap.LoadedModules
	dpdkStatPath      = os.Stat
	dpdkOriginalState = defaultDPDKOriginalState
	dpdkVPPRunning    = defaultDPDKVPPRunning
)

func dpdkDeviceDir(pci string) string {
	return filepath.Join(vppHostRoot(), "sys", "bus", "pci", "devices", pci)
}

func defaultDPDKOriginalState(pci string) (dpdkDriverRestore, error) {
	deviceDir := dpdkDeviceDir(pci)
	ops := nativeDPDKBindOps()
	ops.currentDriver = func(string) (string, error) {
		return currentDriverAt(deviceDir)
	}
	ops.readDriverOverride = func(string) (string, error) {
		return readDriverOverrideAt(deviceDir)
	}
	return readDPDKOriginalState(pci, ops)
}

func defaultDPDKVPPRunning(tree *config.Tree) (bool, error) {
	if conn := GetActiveConnector(); conn != nil && conn.IsConnected() {
		return true, nil
	}
	sockPath := ""
	if tree != nil {
		if vppBlock := tree.GetContainer(componentVPP); vppBlock != nil {
			sockPath, _ = vppBlock.Get("api-socket")
		}
	}
	if sockPath == "" {
		sockPath = defaultVPPAPISocket
		if root := strings.TrimSpace(env.Get(hostRootEnv)); root != "" {
			sockPath = filepath.Join(root, sockPath)
		}
	}
	if _, err := os.Stat(sockPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	dialer := &network.RealDialer{Timeout: 200 * time.Millisecond}
	conn, err := dialer.DialContext(context.Background(), "unix", sockPath)
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) {
			return false, nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	_ = conn.Close()
	return true, nil
}

const dependencySysfs = "sysfs"

// vppDPDKDoctorCheck is the registration register_linux.go installs.
//
// Order 2220 reproduces the sequence the doctor runner printed before the check
// moved onto the registry: after the BMP collector check (2210,
// bgp/plugins/bmp/doctor.go) and before the update-check probes that follow it
// on the 2100 scale internal/component/doctor/doctor_checks.go names.
func vppDPDKDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-dpdk",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        2220,
		Component:    componentVPP,
		Dependencies: []string{dependencyKernel, dependencySysfs},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{doctorVPPDPDKCode, doctorVPPDPDKLeftBoundCode},
		Check:        checkVPPDPDK,
	}
}

// checkVPPDPDK reports, for a config that binds DPDK interfaces under the vpp
// backend, missing VFIO modules, absent configured PCI devices and original
// state that the binder cannot capture. These are all binding prerequisites.
//
// A nil tree is the missing-config phase, which this check does not run in, and
// a context carrying anything else is a runner defect the runner's own type
// assertion reports (doctorTree, internal/component/doctor/registry.go).
func checkVPPDPDK(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	ifaceBlock := tree.GetContainer("interface")
	if ifaceBlock == nil {
		return nil
	}
	backend, _ := ifaceBlock.Get("backend")
	if backend != componentVPP {
		return nil
	}
	vppBlock := tree.GetContainer(componentVPP)
	if vppBlock == nil {
		return nil
	}
	dpdk := vppBlock.GetContainer("dpdk")
	if dpdk == nil {
		return nil
	}
	interfaces := dpdk.GetListOrdered("interface")
	if len(interfaces) == 0 {
		return nil
	}

	var diags []diagnostic.Diagnostic
	var tb textbuf.Buffer
	loaded := dpdkLoadedModules()
	for _, mod := range vfioModules {
		if !loaded[mod] {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     doctorVPPDPDKCode,
				Severity: diagnostic.SeverityError,
				Message:  tb.Reset().Str("VPP DPDK: VFIO kernel module not loaded: ").Str(mod).String(),
				Fix:      "sudo modprobe " + mod,
			})
		}
	}
	vppRunning, vppRunningErr := dpdkVPPRunning(tree)
	for _, iface := range interfaces {
		pci := iface.Key
		if err := validatePCIAddress(pci); err != nil {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     doctorVPPDPDKCode,
				Severity: diagnostic.SeverityError,
				Message:  tb.Reset().Str("VPP DPDK: ").Err(err).String(),
				Fix:      "delete vpp dpdk interface " + pci,
			})
			continue
		}
		sysfsPath := dpdkDeviceDir(pci)
		if _, err := dpdkStatPath(sysfsPath); err != nil {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     doctorVPPDPDKCode,
				Severity: diagnostic.SeverityError,
				Message:  tb.Reset().Str("VPP DPDK: PCI device not found: ").Str(pci).String(),
				Path:     sysfsPath,
				Fix:      "delete vpp dpdk interface " + pci,
			})
			continue
		}
		orig, err := dpdkOriginalState(pci)
		if err != nil {
			diags = append(diags, dpdkOriginalStateDiagnostic(pci, err))
			continue
		}
		if orig.driver != dpdkVFIODriver {
			continue
		}
		if vppRunningErr != nil {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     doctorVPPDPDKLeftBoundCode,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.Reset().Str("VPP DPDK: PCI device ").Str(pci).Str(" is bound to ").Str(dpdkVFIODriver).Str(" and VPP socket status could not be checked: ").Err(vppRunningErr).String(),
				Path:     sysfsPath,
				Fix:      tb.Reset().Str("echo ").Str(pci).Str(" | sudo tee /sys/bus/pci/drivers/vfio-pci/unbind").String(),
			})
			continue
		}
		if !vppRunning {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     doctorVPPDPDKLeftBoundCode,
				Severity: diagnostic.SeverityWarning,
				Message:  tb.Reset().Str("VPP DPDK: PCI device ").Str(pci).Str(" is still bound to ").Str(dpdkVFIODriver).Str(" while VPP is stopped").String(),
				Path:     sysfsPath,
				Fix:      tb.Reset().Str("echo ").Str(pci).Str(" | sudo tee /sys/bus/pci/drivers/vfio-pci/unbind").String(),
			})
		}
	}
	return diags
}

func dpdkOriginalStateDiagnostic(pci string, cause error) diagnostic.Diagnostic {
	path := filepath.Join(sysfsDevDir, pci)
	if native, ok := errors.AsType[*os.PathError](cause); ok {
		path = native.Path
	}
	message := cause.Error()
	fix := "Restore read access to " + path + " before binding this NIC"
	if problem, ok := errors.AsType[*opererr.Error](cause); ok {
		message = problem.Problem() + ": " + problem.Why()
		if evidence := problem.Unwrap(); evidence != nil {
			message += ": " + evidence.Error()
		}
		fix = problem.Fix()
	}
	return diagnostic.Diagnostic{
		Code: doctorVPPDPDKCode, Severity: diagnostic.SeverityError,
		Message: "VPP DPDK: cannot capture original state for PCI device " + pci + ": " + message,
		Path:    path, Actual: cause.Error(), Fix: fix,
	}
}
