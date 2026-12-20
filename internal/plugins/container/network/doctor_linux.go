//go:build linux

// Design: docs/architecture/container/network.md -- Linux forwarding sysctl doctor check
// Related: doctor.go -- defines codeForwardingDisabled and calls probeForwardingDisabled
// Related: forwarding.go -- defines forwardingFamilies and forwardingWanted

package network

import (
	"os"
	"strings"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	forwardingIPv4ProcPath = "/proc/sys/net/ipv4/conf/all/forwarding"
	forwardingIPv6ProcPath = "/proc/sys/net/ipv6/conf/all/forwarding"
	forwardingOffValue     = "0"
)

// readProcFile reads a /proc/sys file. Tests replace it.
var readProcFile = os.ReadFile

func probeForwardingDisabled(wanted forwardingClaims) []rpc.DoctorCheckDiagnostic {
	var findings []rpc.DoctorCheckDiagnostic
	for index, family := range forwardingFamilies {
		if !wanted[index] {
			continue
		}
		path := forwardingIPv4ProcPath
		if !family.ipv4 {
			path = forwardingIPv6ProcPath
		}
		data, err := readProcFile(path)
		if err != nil {
			slogutil.Logger("container.network").Warn("failed to read kernel forwarding sysctl",
				"code", codeForwardingDisabled, "path", path, "key", family.key, "error", err)
			continue
		}
		if strings.TrimSpace(string(data)) != forwardingOffValue {
			continue
		}
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeForwardingDisabled,
			Severity: severityWarning,
			Message:  "IP forwarding is disabled (" + family.key + " is 0), so traffic between container networks and destinations beyond their bridges will not be forwarded",
			Fix:      "set sysctl setting " + family.key + " value 1",
		})
	}
	return findings
}
