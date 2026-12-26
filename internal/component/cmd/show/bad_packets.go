// Design: docs/architecture/diagnostics/production-diagnostics.md -- show system bad-packets handler
// Related: show.go -- ze-cmd:show-system-bad-packets registration and pipe filter declaration
// Related: op_pipe.go -- shared keyed | limit and | first extractors

package show

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/badpacket"
)

const (
	badPacketsCountExample = "ze show system bad-packets | first 16"
	badPacketsPipeExample  = "ze show system bad-packets | limit protocol bgp"
)

// protocolLimitPipeFilter declares the command-owned `| limit protocol <name>`
// pipe operation on `show system bad-packets`.
var protocolLimitPipeFilter = command.PipeFilter{
	Name:        pipeOpLimit,
	Description: "Narrow captured bad packets to one protocol",
	Argument:    command.ArgText,
	Keys:        []string{limitKeyProtocol},
	KeyKinds:    map[string]string{limitKeyProtocol: kindBadPacketProtocol},
}

func extractProtocolPipeTarget(validated command.ValidatedArgs) (protocol string, present bool, refusal *plugin.Response) {
	return extractLimitKeyValue(validated.PipeOperations(), limitKeyProtocol, badPacketsPipeExample)
}

// handleShowSystemBadPackets returns the bounded circular ring of captured
// offending wire frames, newest first, optionally limited by `| first <1..16>`
// and narrowed by `| limit protocol <name>`. A word typed after the command is
// its `| limit protocol` value, rewritten by the dispatcher (the default
// selector in register_limit_kinds.go).
func handleShowSystemBadPackets(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	protocol, _, refusal := extractProtocolPipeTarget(validated)
	if refusal != nil {
		return refusal, nil
	}

	limit, refusal := extractFirstPipeCount(validated.PipeOperations(), badpacket.MaxRecords, badpacket.MaxRecords,
		cmdShowSystemBadPackets, badPacketsCountExample)
	if refusal != nil {
		return refusal, nil
	}

	records := badpacket.Snapshot(limit, protocol)
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"packets":        records,
			keyCount:         len(records),
			"total-recorded": badpacket.Count(),
			"capacity":       badpacket.MaxRecords,
		},
	}, nil
}
