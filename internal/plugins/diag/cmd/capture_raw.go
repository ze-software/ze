// Design: docs/architecture/diagnostics/packet-capture.md -- raw capture activation and pcap export

package cmd

import (
	"encoding/base64"
	"slices"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Each action selects a handler and is echoed in its response.
// enumeration: yang ze-diag-cmd/show/capture/raw/action
const (
	captureRawActionStart = "start"
	captureRawActionStop  = "stop"
	captureRawActionDump  = "dump"
)

// The response payload keys: the action every answer echoes, and the three
// one captured frame carries.
const (
	keyAction    = "action"
	keyTimestamp = "timestamp"
	keyDirection = "direction"
	keyBytes     = "bytes"
)

func handleCaptureRaw(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	action := ""
	protocol := ""
	format := "json"
	limit, _, refusal := captureFirstCount(validated.PipeOperations(), "show capture raw dump")
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	for _, a := range args {
		if captureRawProtocols[a] {
			protocol = a
			continue
		}
		switch a {
		case captureRawActionStart, captureRawActionStop, captureRawActionDump:
			action = a
		case fmtPcap, "json":
			format = a
		}
	}

	switch action {
	case captureRawActionStart:
		return captureRawStart(ctx, protocol)
	case captureRawActionStop:
		return captureRawStop(ctx, protocol)
	case captureRawActionDump:
		return captureRawDump(ctx, protocol, format, limit)
	default:
		// The action words are the YANG enumeration, so an empty action is the
		// only value that reaches here: the operator typed none.
		return plugin.OperatorErrorResponse(opererr.New(
			"show capture raw: no action given",
			"the command starts, stops or dumps a capture of protocol messages "+
				"(show capture raw start|stop|dump [l2tp|bgp|bfd] [pcap|json] | first N), and does nothing without one",
			"show capture raw dump")), nil
	}
}

// captureRawStartRefusal answers an error when the operator named bgp or bfd
// and that capture did not start. Answering done with `started: []` read as
// "capturing" while nothing was, so a later dump came back empty with no
// reason. A start with no protocol named lists what started, as before.
func captureRawStartRefusal(protocol string, started []string) *plugin.Response {
	if protocol != capBGP && protocol != capBFD {
		return nil
	}
	if slices.Contains(started, protocol) {
		return nil
	}
	if protocol == capBGP {
		return &plugin.Response{Status: plugin.StatusError, Error: "capture-raw start bgp: no running " +
			"BGP reactor offers raw capture, so nothing would be captured; check BGP is configured " +
			"and its peers are up with `ze show bgp`"}
	}
	return &plugin.Response{Status: plugin.StatusError, Error: "capture-raw start bfd: the BFD plugin " +
		"is not loaded, so nothing would be captured; configure a `bfd` block, then check its " +
		"sessions with `ze show bfd`"}
}

func captureRawStart(ctx *pluginserver.CommandContext, protocol string) (*plugin.Response, error) { //nolint:dupl // start/stop symmetry is intentional
	started := []string{}
	started = captureRawL2TPStart(started, protocol)
	if protocol == "" || protocol == capBGP {
		if ctx != nil && ctx.Reactor() != nil {
			if rcp, ok := ctx.Reactor().(plugin.BGPRawCaptureProvider); ok {
				rcp.EnableRawCapture()
				started = append(started, capBGP)
			}
		}
	}
	if protocol == "" || protocol == capBFD {
		if bfdRawCapture := bfdapi.RawCaptureProvider(); bfdRawCapture != nil {
			bfdRawCapture.EnableRawCapture()
			started = append(started, capBFD)
		}
	}
	if refusal := captureRawStartRefusal(protocol, started); refusal != nil {
		return refusal, nil
	}
	data := plugin.Map{
		keyAction: captureRawActionStart,
		"started": started,
	}
	if note := captureRawL2TPNote(protocol); note != "" {
		data["l2tp"] = note
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: data}, nil
}

func captureRawStop(ctx *pluginserver.CommandContext, protocol string) (*plugin.Response, error) { //nolint:dupl // start/stop symmetry is intentional
	stopped := []string{}
	stopped = captureRawL2TPStop(stopped, protocol)
	if protocol == "" || protocol == capBGP {
		if ctx != nil && ctx.Reactor() != nil {
			if rcp, ok := ctx.Reactor().(plugin.BGPRawCaptureProvider); ok {
				rcp.DisableRawCapture()
				stopped = append(stopped, capBGP)
			}
		}
	}
	if protocol == "" || protocol == capBFD {
		if bfdRawCapture := bfdapi.RawCaptureProvider(); bfdRawCapture != nil {
			bfdRawCapture.DisableRawCapture()
			stopped = append(stopped, capBFD)
		}
	}
	data := plugin.Map{
		keyAction: captureRawActionStop,
		"stopped": stopped,
	}
	if note := captureRawL2TPNote(protocol); note != "" {
		data["l2tp"] = note
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: data}, nil
}

func captureRawDump(ctx *pluginserver.CommandContext, protocol, format string, limit int) (*plugin.Response, error) {
	result := map[string]any{keyAction: captureRawActionDump}

	// The l2tp branch lives in capture_raw_l2tp.go (//go:build ze_l2tp)
	// with a not-in-this-build stub counterpart.
	captureRawL2TPDump(result, protocol, format, limit)

	if protocol == "" || protocol == capBGP {
		if ctx != nil && ctx.Reactor() != nil {
			if rcp, ok := ctx.Reactor().(plugin.BGPRawCaptureProvider); ok {
				entries := rcp.BGPRawCaptureSnapshot(limit)
				switch {
				case entries == nil:
					result["bgp"] = "raw capture not enabled (use capture-raw start bgp)"
				case format == fmtPcap:
					pcapData, err := exportBGPPcap(entries)
					if err != nil {
						result["bgp-error"] = err.Error()
					} else {
						result["bgp-pcap"] = base64.StdEncoding.EncodeToString(pcapData)
						result["bgp-packets"] = len(entries)
					}
				default:
					rows := make([]map[string]any, 0, len(entries))
					for _, e := range entries {
						rows = append(rows, map[string]any{
							keyTimestamp: e.Timestamp,
							keyDirection: e.Direction,
							keyBytes:     len(e.Data),
						})
					}
					result["bgp"] = rows
					result["bgp-count"] = len(rows)
				}
			}
		} else if protocol == capBGP {
			result["bgp"] = "reactor not available"
		}
	}

	if protocol == "" || protocol == capBFD {
		bfdRawCapture := bfdapi.RawCaptureProvider()
		if bfdRawCapture == nil {
			if protocol == capBFD {
				result["bfd"] = "BFD plugin not loaded"
			}
		} else {
			entries := bfdRawCapture.BFDRawCaptureSnapshot(limit)
			switch {
			case entries == nil:
				result["bfd"] = "raw capture not enabled (use capture-raw start bfd)"
			case format == fmtPcap:
				pcapData, err := exportBFDPcap(entries)
				if err != nil {
					result["bfd-error"] = err.Error()
				} else {
					result["bfd-pcap"] = base64.StdEncoding.EncodeToString(pcapData)
					result["bfd-packets"] = len(entries)
				}
			default:
				rows := make([]map[string]any, 0, len(entries))
				for _, e := range entries {
					rows = append(rows, map[string]any{
						keyTimestamp: e.Timestamp,
						keyDirection: e.Direction,
						keyBytes:     len(e.Data),
					})
				}
				result["bfd"] = rows
				result["bfd-count"] = len(rows)
			}
		}
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(result)}, nil
}
