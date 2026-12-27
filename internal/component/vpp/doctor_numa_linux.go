//go:build linux

// Design: docs/architecture/vpp-host-tuning.md -- ze doctor check for VPP NUMA node alignment

package vpp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/cpulist"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func vppNUMAAlignmentDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-numa-alignment",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        822,
		Component:    componentVPP,
		Dependencies: []string{dependencyKernel, dependencySysfs},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{doctorVPPNUMAAlignmentCode},
		Check:        checkVPPNUMAAlignment,
	}
}

// vppSettingsFromDoctorContext extracts enabled, Ze-managed VPP settings from
// the doctor context tree. Reports applicable=false when VPP is absent,
// disabled, or external.
func vppSettingsFromDoctorContext(ctx diagnostic.DoctorCheckContext) (*VPPSettings, bool, error) {
	if ctx.Tree == nil {
		return nil, false, nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return nil, false, fmt.Errorf("unexpected doctor config tree type %T", ctx.Tree)
	}
	if tree == nil {
		return nil, false, nil
	}
	container := tree.GetContainer(componentVPP)
	if container == nil {
		return nil, false, nil
	}
	data, err := json.Marshal(container.ToPluginMap())
	if err != nil {
		return nil, false, fmt.Errorf("encode vpp config: %w", err)
	}
	settings, err := ParseSettings(data)
	if err != nil {
		return nil, false, err
	}
	if !settings.Enabled {
		return nil, false, nil
	}
	if settings.External {
		return nil, false, nil
	}
	return settings, true, nil
}

// checkVPPNUMAAlignment checks multi-node NUMA alignment between DPDK PCI
// devices and VPP worker cores, plus active kernel.numa_balancing. Single-node
// hosts and external VPP deployments remain silent.
func checkVPPNUMAAlignment(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	settings, ok, err := vppSettingsFromDoctorContext(ctx)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPNUMAAlignmentCode,
			Severity: diagnostic.SeverityError,
			Message:  "VPP NUMA alignment: cannot read VPP configuration: " + err.Error(),
			Fix:      "ze config validate",
		}}
	}
	// refuse-by-default: guards vppNUMAAlignmentDoctorCheck -- absent, disabled, or external VPP needs no NUMA alignment check
	if !ok {
		return nil
	}
	root := vppHostRoot()
	cpuInfo, err := (&host.Detector{Root: root}).DetectCPU()
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPNUMAAlignmentCode,
			Severity: diagnostic.SeverityError,
			Message:  "VPP NUMA alignment: cannot read host CPU topology: " + err.Error(),
			Fix:      "Ensure /proc/cpuinfo and /sys/devices/system/node are readable",
		}}
	}
	if len(cpuInfo.NUMANodes) <= 1 {
		return nil
	}

	diags := evaluateVPPDPDKNUMAAlignment(root, settings, cpuInfo)
	if diag, warn := evaluateVPPNUMABalancing(root); warn {
		diags = append(diags, diag)
	}
	return diags
}

func evaluateVPPDPDKNUMAAlignment(root string, settings *VPPSettings, cpuInfo *host.CPUInfo) []diagnostic.Diagnostic {
	if len(settings.DPDK.Interfaces) == 0 {
		return nil
	}
	if !hasConfiguredWorkers(settings.CPU) {
		return nil
	}
	inv, err := hostCPUInventory()
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPNUMAAlignmentCode,
			Severity: diagnostic.SeverityError,
			Message:  "VPP NUMA alignment: cannot read host CPU inventory: " + err.Error(),
			Fix:      "Ensure /sys/devices/system/cpu/online is readable",
		}}
	}
	workerCores, err := resolveWorkerCores(&settings.CPU, inv)
	// refuse-by-default: guards vppNUMAAlignmentDoctorCheck -- invalid CPU placement is already refused by config validation
	if err != nil {
		return nil
	}
	if len(workerCores) == 0 {
		return nil
	}

	coreNode := make(map[int]int, len(cpuInfo.Cores))
	for i := range cpuInfo.Cores {
		if cpuInfo.Cores[i].NUMANode != nil {
			coreNode[cpuInfo.Cores[i].CPU] = *cpuInfo.Cores[i].NUMANode
		}
	}

	workerNodes := make(map[int]bool)
	var workerNodeIDs []int
	for _, core := range workerCores {
		nodeID, known := coreNode[int(core)]
		if !known {
			continue
		}
		if !workerNodes[nodeID] {
			workerNodes[nodeID] = true
			workerNodeIDs = append(workerNodeIDs, nodeID)
		}
	}
	if len(workerNodeIDs) == 0 {
		return nil
	}
	slices.Sort(workerNodeIDs)
	workerCoreList := cpulist.Format(workerCores)
	workerNodeList := formatNodeIDs(workerNodeIDs)

	var diags []diagnostic.Diagnostic
	var tb textbuf.Buffer
	for _, dev := range settings.DPDK.Interfaces {
		nicNode, known := host.PCIDeviceNUMANode(root, dev.PCIAddress)
		if !known {
			continue
		}
		if nicNode < 0 {
			continue
		}
		if workerNodes[nicNode] && len(workerNodes) == 1 {
			continue
		}
		msg := tb.Reset().Str("VPP NUMA alignment: DPDK NIC ").Str(dev.PCIAddress).
			Str(" is on NUMA node ").Int(int64(nicNode)).
			Str(", while VPP worker cores ").Str(workerCoreList).
			Str(" run on NUMA node(s) ").Str(workerNodeList).
			Str("; pin workers to NUMA node ").Int(int64(nicNode)).
			Str(" and isolate them with isolcpus").String()
		diags = append(diags, diagnostic.Diagnostic{
			Code:     doctorVPPNUMAAlignmentCode,
			Severity: diagnostic.SeverityWarning,
			Path:     filepath.Join(sysfsDevDir, strings.ToLower(dev.PCIAddress), "numa_node"),
			Message:  msg,
			Fix:      numaWorkerAlignmentFix(nicNode, cpuInfo.NUMANodes),
		})
	}
	return diags
}

func evaluateVPPNUMABalancing(root string) (diagnostic.Diagnostic, bool) {
	numaBalPath := filepath.Join(root, "proc", "sys", "kernel", "numa_balancing")
	data, err := os.ReadFile(numaBalPath) //nolint:gosec // procfs or test fixture root
	if err != nil {
		return diagnostic.Diagnostic{}, false
	}
	if strings.TrimSpace(string(data)) != "1" {
		return diagnostic.Diagnostic{}, false
	}
	return diagnostic.Diagnostic{
		Code:     doctorVPPNUMAAlignmentCode,
		Severity: diagnostic.SeverityWarning,
		Path:     numaBalPath,
		Actual:   "1",
		Expected: "0",
		Message:  "VPP NUMA alignment: kernel.numa_balancing is active (1) on a multi-node VPP host, which can migrate VPP hugepage-backed memory across NUMA nodes; disable via sysctl or numa_balancing=disable on the boot cmdline",
		Fix:      vppNUMABalancingFix,
	}, true
}

func hasConfiguredWorkers(cpu CPUSettings) bool {
	if len(cpu.WorkerCores) > 0 {
		return true
	}
	if cpu.Workers != nil && *cpu.Workers > 0 {
		return true
	}
	return false
}

func formatNodeIDs(ids []int) string {
	var tb textbuf.Buffer
	for i, id := range ids {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Int(int64(id))
	}
	return tb.String()
}

func numaWorkerAlignmentFix(nicNode int, nodes []host.NUMANodeInfo) string {
	for i := range nodes {
		if nodes[i].ID != nicNode {
			continue
		}
		var ids []uint8
		for _, cpu := range nodes[i].CPUs {
			if cpu >= 0 && cpu <= cpulist.IDMax {
				ids = append(ids, uint8(cpu))
			}
		}
		if len(ids) > 0 {
			return "set vpp cpu worker-cores " + cpulist.Format(ids)
		}
	}
	return "set vpp cpu worker-cores <node-" + strconv.Itoa(nicNode) + "-cpus>"
}
