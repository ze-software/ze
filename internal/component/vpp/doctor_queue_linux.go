//go:build linux

// Design: docs/architecture/vpp-host-tuning.md -- ze doctor check for VPP DPDK queue bounds

package vpp

import (
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func vppDPDKQueuesDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-dpdk-queues",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        2221,
		Component:    componentVPP,
		Dependencies: []string{dependencyKernel, dependencySysfs},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{doctorVPPDPDKQueuesUnreadableCode, doctorVPPDPDKQueuesSkippedCode},
		Check:        checkVPPDPDKQueues,
	}
}

func checkVPPDPDKQueues(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	settings, ok, err := vppSettingsFromDoctorContext(ctx)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     doctorVPPDPDKQueuesUnreadableCode,
			Severity: diagnostic.SeverityError,
			Message:  "VPP DPDK queues: cannot read VPP configuration: " + err.Error(),
			Fix:      validateCmd,
		}}
	}
	// refuse-by-default: guards vppDPDKQueuesDoctorCheck -- absent, disabled, or external VPP needs no DPDK queue check
	if !ok {
		return nil
	}
	if len(settings.DPDK.Interfaces) == 0 {
		return nil
	}

	var diags []diagnostic.Diagnostic
	var tb textbuf.Buffer
	for _, iface := range settings.DPDK.Interfaces {
		hasRx := iface.RxQueues != nil && *iface.RxQueues > 0
		hasTx := iface.TxQueues != nil && *iface.TxQueues > 0
		if !hasRx && !hasTx {
			continue
		}

		probe := probeDPDKQueueBounds(iface.PCIAddress)
		if probe.state == dpdkBoundVFIO {
			continue
		}

		reason, unreadable := dpdkQueueProbeUnreadableReason(probe, hasRx, hasTx)
		if !unreadable {
			continue
		}

		fix := "set vpp dpdk interface " + iface.PCIAddress + " tx-queues 0"
		if hasRx {
			fix = "set vpp dpdk interface " + iface.PCIAddress + " rx-queues 0"
		}
		tb.Reset().Str("VPP DPDK queues: cannot verify queue bounds for PCI device ").Str(iface.PCIAddress)
		if probe.netdev != "" {
			tb.Str(" (").Str(probe.netdev).Byte(')')
		}
		tb.Str(": ").Str(reason)

		diags = append(diags, diagnostic.Diagnostic{
			Code:     doctorVPPDPDKQueuesUnreadableCode,
			Severity: diagnostic.SeverityWarning,
			Path:     filepath.Join(sysfsDevDir, strings.ToLower(iface.PCIAddress)),
			Message:  tb.String(),
			Fix:      fix,
		})
	}
	return diags
}

func dpdkQueueProbeUnreadableReason(probe dpdkNICQueueProbe, hasRx, hasTx bool) (string, bool) {
	if probe.probeErr != nil {
		return probe.probeErr.Error(), true
	}
	if probe.netdev == "" {
		return "no kernel netdev found under sysfs", true
	}
	if hasRx && probe.bounds.MaxRx <= 0 {
		return "ETHTOOL_GCHANNELS on " + probe.netdev + " reported no receive channel maximum", true
	}
	if hasTx && probe.bounds.MaxTx <= 0 {
		return "ETHTOOL_GCHANNELS on " + probe.netdev + " reported no transmit channel maximum", true
	}
	return "", false
}
