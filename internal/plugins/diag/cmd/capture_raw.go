// Design: docs/architecture/diagnostics/packet-capture.md -- raw capture activation and pcap export

package cmd

import (
	"encoding/base64"
	"slices"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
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

// The leaves of show capture raw (ze-diag-cmd). Each is an enumeration, and
// no value belongs to two of them, so a word typed without its keyword fills
// the one leaf whose enumeration holds it.
const (
	leafCaptureAction   = "action"
	leafCaptureProtocol = "protocol"
	leafCaptureFormat   = "format"
	fmtJSON             = "json"
)

// captureRawUsage is the grammar the leaves above state.
const captureRawUsage = "show capture raw start|stop|dump [l2tp|bgp|bfd] [pcap|json] | first N"

// enumeration: yang ze-diag-cmd/show/capture/raw/action
var captureRawActions = map[string]bool{
	captureRawActionStart: true,
	captureRawActionStop:  true,
	captureRawActionDump:  true,
}

// enumeration: yang ze-diag-cmd/show/capture/raw/format
var captureRawFormats = map[string]bool{
	fmtPcap: true,
	fmtJSON: true,
}

// captureRawCall is what one show capture raw line asks for.
type captureRawCall struct {
	action   string // empty only on a call the model did not judge
	protocol string // empty for every protocol
	format   string
}

func handleCaptureRaw(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	limit, _, refusal := captureFirstCount(validated.PipeOperations(), "show capture raw dump")
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}
	call, refusal := captureRawLeaves(validated)
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), nil
	}

	switch call.action {
	case captureRawActionStart:
		return captureRawStart(ctx, call.protocol)
	case captureRawActionStop:
		return captureRawStop(ctx, call.protocol)
	case captureRawActionDump:
		return captureRawDump(ctx, call.protocol, call.format, limit)
	default:
		// captureRawLeaves takes an action only from its enumeration, and the
		// model makes the leaf mandatory, so every route refuses a line with
		// no action first. Only a call built without the model reaches here.
		return plugin.OperatorErrorResponse(opererr.New(
			"show capture raw: no action given",
			"the command starts, stops or dumps a capture of protocol messages "+
				"("+captureRawUsage+"), and does nothing without one",
			"show capture raw dump")), nil
	}
}

// captureRawLeaves reads the action, protocol and format leaves: each typed
// after its keyword, or the word typed without one that its enumeration holds,
// as the model placed it. A word no unfilled leaf takes is a word the grammar
// does not declare, and is refused.
func captureRawLeaves(validated command.ValidatedArgs) (captureRawCall, *opererr.Error) {
	call := captureRawCall{format: fmtJSON}
	leaves := [...]struct {
		name   string
		values map[string]bool
		into   *string
	}{
		{leafCaptureAction, captureRawActions, &call.action},
		{leafCaptureProtocol, captureRawProtocols, &call.protocol},
		{leafCaptureFormat, captureRawFormats, &call.format},
	}
	var filled [len(leaves)]bool
	for i := range leaves {
		if value, typed := validated.Keyed(leaves[i].name); typed {
			*leaves[i].into, filled[i] = value, true
		}
	}
	for _, word := range validated.PositionalTokens() {
		placed := false
		for i := range leaves {
			if filled[i] {
				continue
			}
			if !leaves[i].values[word] {
				continue
			}
			*leaves[i].into, filled[i], placed = word, true, true
			break
		}
		if placed {
			continue
		}
		var problem textbuf.Buffer
		problem.Str("show capture raw: unexpected word ").Quoted(word)
		return captureRawCall{}, opererr.New(problem.String(),
			"the command takes one action, at most one protocol and at most one format ("+captureRawUsage+")",
			"show capture raw dump")
	}
	return call, nil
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
		return &plugin.Response{Status: plugin.StatusError, Error: "show capture raw action start protocol bgp: no running " +
			"BGP reactor offers raw capture, so nothing would be captured; check BGP is configured " +
			"and its peers are up with `ze show bgp`"}
	}
	return &plugin.Response{Status: plugin.StatusError, Error: "show capture raw action start protocol bfd: the BFD plugin " +
		"is not loaded, so nothing would be captured; configure a `bfd` block, then check its " +
		"sessions with `ze show bfd`"}
}

func captureRawStart(ctx *plugindispatch.CommandContext, protocol string) (*plugin.Response, error) { //nolint:dupl // start/stop symmetry is intentional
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

func captureRawStop(ctx *plugindispatch.CommandContext, protocol string) (*plugin.Response, error) { //nolint:dupl // start/stop symmetry is intentional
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

func captureRawDump(ctx *plugindispatch.CommandContext, protocol, format string, limit int) (*plugin.Response, error) {
	result := map[string]any{keyAction: captureRawActionDump}

	// The l2tp branch lives in capture_raw_l2tp.go (//go:build ze_l2tp)
	// with a not-in-this-build stub counterpart.
	captureRawL2TPDump(result, protocol, format, limit)

	if protocol == "" || protocol == capBGP {
		reactor, _, noBGP := plugindispatch.RequireBGP(ctx, noBGPToCapture)
		if noBGP == nil {
			if rcp, ok := reactor.(plugin.BGPRawCaptureProvider); ok {
				entries := rcp.BGPRawCaptureSnapshot(limit)
				switch {
				case entries == nil:
					result["bgp"] = "raw capture not enabled (use show capture raw action start protocol bgp)"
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
			result["bgp"] = noBGP.Error()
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
				result["bfd"] = "raw capture not enabled (use show capture raw action start protocol bfd)"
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
