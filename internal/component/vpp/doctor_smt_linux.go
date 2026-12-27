//go:build linux

// Design: docs/architecture/vpp-host-tuning.md -- ze doctor check for VPP worker SMT sibling isolation

package vpp

import (
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/cpulist"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func vppSMTSiblingsDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-smt-siblings",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        823,
		Component:    componentVPP,
		Dependencies: []string{dependencyKernel},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{doctorVPPSMTSiblingsCode},
		Check:        checkVPPSMTSiblings,
	}
}

// checkVPPSMTSiblings warns when any resolved VPP worker core shares an SMT
// physical core with a sibling CPU that is neither another VPP worker nor
// isolated by the kernel. Non-SMT cores remain silent.
func checkVPPSMTSiblings(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	settings, ok, err := vppSettingsFromDoctorContext(ctx)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPSMTSiblingsCode,
			Severity: diagnostic.SeverityError,
			Message:  "VPP SMT siblings: cannot read VPP configuration: " + err.Error(),
			Fix:      "ze config validate",
		}}
	}
	// refuse-by-default: guards vppSMTSiblingsDoctorCheck -- absent, disabled, or external VPP needs no SMT sibling check
	if !ok {
		return nil
	}
	if !hasConfiguredWorkers(settings.CPU) {
		return nil
	}
	root := vppHostRoot()
	cpuInfo, err := (&host.Detector{Root: root}).DetectCPU()
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPSMTSiblingsCode,
			Severity: diagnostic.SeverityError,
			Message:  "VPP SMT siblings: cannot read host CPU topology: " + err.Error(),
			Fix:      "Ensure /proc/cpuinfo and /sys/devices/system/cpu/topology are readable",
		}}
	}
	inv, err := hostCPUInventory()
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPSMTSiblingsCode,
			Severity: diagnostic.SeverityError,
			Message:  "VPP SMT siblings: cannot read host CPU inventory: " + err.Error(),
			Fix:      "Ensure /sys/devices/system/cpu/online is readable",
		}}
	}
	workerCores, err := resolveWorkerCores(&settings.CPU, inv)
	// refuse-by-default: guards vppSMTSiblingsDoctorCheck -- invalid CPU placement is already refused by config validation
	if err != nil {
		return nil
	}
	if len(workerCores) == 0 {
		return nil
	}
	return evaluateVPPSMTSiblings(workerCores, inv, cpuInfo)
}

func evaluateVPPSMTSiblings(workerCores []uint8, inv CPUInventory, cpuInfo *host.CPUInfo) []diagnostic.Diagnostic {
	workerSet := make(map[int]bool, len(workerCores))
	for _, core := range workerCores {
		workerSet[int(core)] = true
	}
	coreByCPU := make(map[int]host.CoreInfo, len(cpuInfo.Cores))
	for i := range cpuInfo.Cores {
		coreByCPU[cpuInfo.Cores[i].CPU] = cpuInfo.Cores[i]
	}

	var diags []diagnostic.Diagnostic
	var tb textbuf.Buffer
	for _, worker := range workerCores {
		core, ok := coreByCPU[int(worker)]
		if !ok {
			continue
		}
		if len(core.SMTSiblings) == 0 {
			continue
		}
		var exposed []uint8
		for _, sib := range core.SMTSiblings {
			if sib < 0 {
				continue
			}
			if sib > cpulist.IDMax {
				continue
			}
			if workerSet[sib] {
				continue
			}
			if inv.IsolationKnown && inv.isolatedContains(uint8(sib)) {
				continue
			}
			exposed = append(exposed, uint8(sib))
		}
		if len(exposed) == 0 {
			continue
		}
		slices.Sort(exposed)
		sibList := cpulist.Format(exposed)
		msg := tb.Reset().Str("VPP SMT siblings: worker core ").Int(int64(worker)).
			Str(" shares a physical core with unisolated SMT sibling ").Str(sibList).
			Str("; isolate the sibling with isolcpus (or image.isolated-cpus) or assign it as a VPP worker").String()
		diags = append(diags, diagnostic.Diagnostic{
			Code:     doctorVPPSMTSiblingsCode,
			Severity: diagnostic.SeverityWarning,
			Message:  msg,
			Fix:      "isolcpus=" + sibList + " (or set vpp cpu worker-cores " + strconv.Itoa(int(worker)) + "," + sibList + ")",
		})
	}
	return diags
}
