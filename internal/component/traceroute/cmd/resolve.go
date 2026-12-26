// Design: docs/architecture/resolve.md -- resolve traceroute command handler
// Related: traceroute.go -- doTracerouteCtx internal ICMP engine shared with show traceroute

package cmd

import (
	"errors"
	"net/netip"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/probe"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// leafSource is the leaf of the address `resolve traceroute` binds its socket to.
const leafSource = "source"

// tracerouteRequest is the option set `resolve traceroute` parses out of its
// arguments, before any of it reaches the network.
type tracerouteRequest struct {
	source  netip.Addr
	maxHops int
	timeout time.Duration
	probes  int
	df      probe.DFMode
}

// handleResolveTraceroute is the RPC handler for `resolve traceroute`
// (ze-traceroute:resolve-traceroute): ICMP traceroute with optional source binding.
func handleResolveTraceroute(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	target, found := validated.Value(probe.Destination)
	if !found {
		return plugin.OperatorErrorResponse(opererr.New("resolve traceroute names no destination",
			"The command probes one host name or IP address", "resolve traceroute <destination>")), nil
	}
	if err := probe.ValidateTarget(target); err != nil {
		return errResolveResponse(err.Error()), nil
	}

	req, err := parseResolveTracerouteArgs(validated)
	if err != nil {
		return refusalResponse(err), nil
	}

	// The source address decides the family the target resolves in.
	dest, err := probe.ResolveTargetFrom(target, req.source)
	if err != nil {
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(refusal), nil
		}
		var tb textbuf.Buffer
		tb.Str("traceroute: invalid target ").Str(strconv.Quote(target)).Str(": ").Err(err)
		return errResolveResponse(tb.String()), nil
	}

	hops, trErr := doTracerouteCtx(ctx.Context(), dest, req.maxHops, req.timeout, req.probes, tracerouteOpts{source: req.source, df: req.df})
	if trErr != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: trErr.Error()}, nil //nolint:nilerr // operational error in Response
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{
		fieldHops: hops,
	}}, nil
}

// parseResolveTracerouteArgs reads the options of `resolve traceroute` from
// the leaves the model validated, through the readers `show traceroute` uses
// for the same keywords. It runs before the target is resolved, because the
// source it reads decides which address family the target is resolved in.
func parseResolveTracerouteArgs(validated command.ValidatedArgs) (tracerouteRequest, error) {
	req := tracerouteRequest{
		maxHops: defaultTracerouteMaxHops,
		timeout: defaultTracerouteTimeout,
		probes:  defaultTracerouteProbes,
		df:      probe.DFOff,
	}
	var err error
	if value, typed := validated.Keyed(leafSource); typed {
		if req.source, err = probe.ParseSource(value); err != nil {
			return req, err
		}
	}
	if value, typed := validated.Keyed(leafMaxHops); typed {
		if req.maxHops, err = tracerouteMaxHopsOf(value); err != nil {
			return req, err
		}
	}
	if value, typed := validated.Keyed(argTimeout); typed {
		if req.timeout, err = tracerouteTimeoutOf(value); err != nil {
			return req, err
		}
	}
	if value, typed := validated.Keyed(leafProbes); typed {
		if req.probes, err = tracerouteProbesOf(value); err != nil {
			return req, err
		}
	}
	if value, typed := validated.Keyed(probe.DFKeyword); typed {
		if req.df, err = tracerouteDFOf(value); err != nil {
			return req, err
		}
	}
	return req, nil
}

// refusalResponse answers err as it reads. An *opererr.Error keeps its why and
// its fix, so a handler that returns one never flattens it.
func refusalResponse(err error) *plugin.Response {
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return plugin.OperatorErrorResponse(refusal)
	}
	return errResolveResponse(err.Error())
}

func errResolveResponse(msg string) *plugin.Response {
	return &plugin.Response{Status: plugin.StatusError, Error: msg}
}
