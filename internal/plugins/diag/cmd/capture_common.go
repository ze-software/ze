// Design: docs/architecture/diagnostics/packet-capture.md -- shared capture constants and helpers

package cmd

import (
	"strconv"
)

// enumeration: exempt (these are the subsystem selectors `diag capture` takes, not plugin names)
const (
	argCount               = "count"
	msgSubsystemNotRunning = "subsystem not running"

	capL2TP = "l2tp"
	capBGP  = "bgp"
	capBFD  = "bfd"

	fmtPcap = "pcap"
)

// enumeration: yang ze-diag-cmd/show/capture/raw/protocol
var captureRawProtocols = map[string]bool{
	capL2TP: true,
	capBGP:  true,
	capBFD:  true,
}

// enumeration: yang ze-diag-cmd/show/capture/protocol
var captureProtocols = map[string]bool{
	capL2TP: true,
	capBGP:  true,
}

func extractCountFilter(args []string) int {
	for i, a := range args {
		if a == argCount && i+1 < len(args) {
			n, err := strconv.Atoi(args[i+1])
			if err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}
