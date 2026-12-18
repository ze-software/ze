// Design: docs/architecture/diagnostics/packet-capture.md -- shared capture constants and helpers

package cmd

import (
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// enumeration: exempt (these are the subsystem selectors `diag capture` takes, not plugin names)
const (
	capL2TP = "l2tp"
	capBGP  = "bgp"
	capBFD  = "bfd"

	fmtPcap = "pcap"
)

// noBGPToCapture says what a BGP capture cannot show on a daemon that runs no
// BGP (plugin.BGPNotRunning).
const noBGPToCapture = "there are no BGP messages to capture"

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

// cmdShowCapture is the command path of the BGP and L2TP message capture, as
// its registrations and refusals name it.
const cmdShowCapture = "show capture"

// cmdCaptureInterface is the command path of the live interface capture, as
// its refusals name it.
const cmdCaptureInterface = "show capture interface"

// The command-owned pipe operations of the capture commands.
const (
	pipeOpLimit  = "limit"
	pipeOpFirst  = "first"
	limitKeyPeer = "peer"
)

// captureFirstExample is the count the fix of a refused `| first` offers.
const captureFirstExample = 100

// captureFirstCount reads the `| first <n>` operations of a capture command:
// present reports whether the chain carries one, the smallest count wins, and
// a count that is not a number of 1 or more is refused rather than read as
// "every message". line is the command the refusal's fix completes with a
// valid `| first`.
func captureFirstCount(ops []command.PipeOperation, line string) (count int, present bool, refusal *opererr.Error) { //nolint:unparam // present is read by handleCaptureInterface in capture_interface_linux.go; only a non-Linux build leaves it unread
	const why = "| first takes one whole number of 1 or more: the count of messages to keep"
	var fix textbuf.Buffer
	fix.Str(line).Str(" | first ").Int(captureFirstExample)
	for _, op := range ops {
		if !strings.EqualFold(op.Name, pipeOpFirst) {
			continue
		}
		var problem textbuf.Buffer
		if len(op.Args) != 1 {
			problem.Str(line).Str(": | first needs one message count")
			return 0, true, opererr.New(problem.String(), why, fix.String())
		}
		n, convErr := strconv.Atoi(strings.TrimSpace(op.Args[0]))
		if convErr != nil {
			problem.Str(line).Str(": | first ").Quoted(op.Args[0]).Str(" is not a number")
			return 0, true, opererr.New(problem.String(), why, fix.String())
		}
		if n < 1 {
			problem.Str(line).Str(": | first ").Int(int64(n)).Str(" is below 1")
			return 0, true, opererr.New(problem.String(), why, fix.String())
		}
		if !present || n < count {
			count = n
		}
		present = true
	}
	return count, present, nil
}

// capturePeerFilter returns the address `| limit peer <addr>` names, empty
// when the chain carries none (every peer). The key's value kind is
// ip-address, so the dispatcher has already refused a value that is not an
// address: the BGP and L2TP capture rings parse it with netip.ParseAddr and
// match by address alone.
func capturePeerFilter(ops []command.PipeOperation) string {
	values := command.PipeKeyValues(ops, pipeOpLimit, limitKeyPeer)
	if len(values) == 0 {
		return ""
	}
	return strings.TrimSpace(values[len(values)-1])
}
