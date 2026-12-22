// Design: docs/architecture/resolve.md -- resolve ping command handler
// Related: ping.go -- doPing internal ICMP engine shared with show ping

package cmd

import (
	"errors"
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/probe"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// argSource is the keyword of the address `resolve ping` binds its socket to.
const argSource = "source"

// handleResolvePing is the RPC handler for `resolve ping` (ze-ping:resolve-ping):
// ICMP echo requests with optional source binding, count, and payload size. It
// reads the values the model bound to each leaf, never the typed words.
func handleResolvePing(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	target, found := validated.Value(probe.Destination)
	if !found {
		return plugin.OperatorErrorResponse(opererr.New("resolve ping names no destination",
			"The command probes one host name or IP address", "resolve ping <destination>")), nil
	}
	if err := probe.ValidateTarget(target); err != nil {
		return errResolveResponse(err.Error()), nil
	}

	count := 4
	timeout := defaultPingTimeout
	opts := pingOpts{df: probe.DFOff}

	if value, typed := validated.Keyed(argSource); typed {
		source, err := probe.ParseSource(value)
		if err != nil {
			return refusalResponse(err), nil
		}
		opts.source = source
	}
	if value, typed := validated.Keyed(argCount); typed {
		if err := validateUint(value, argCount, 1, maxPingCount); err != nil {
			return errResolveResponse(err.Error()), nil
		}
		count, _ = strconv.Atoi(value)
	}
	if value, typed := validated.Keyed(argSize); typed {
		if err := validateUint(value, argSize, 1, maxPingSize); err != nil {
			return errResolveResponse(err.Error()), nil
		}
		opts.size, _ = strconv.Atoi(value)
	}
	if value, typed := validated.Keyed(probe.DFKeyword); typed {
		mode, err := probe.DFModeOfValue(value)
		if err != nil {
			return errResolveResponse("ping: " + err.Error()), nil //nolint:nilerr // operational error in Response
		}
		opts.df = mode
	}

	// The destination is resolved last because it can ask a DNS server, and a
	// line whose other values are refused asks nothing. The source decides the
	// family it resolves in.
	dest, err := probe.ResolveTargetFrom(target, opts.source)
	if err != nil {
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(refusal), nil
		}
		var tb textbuf.Buffer
		tb.Str("ping: invalid destination ").Str(strconv.Quote(target)).Str(": ").Err(err)
		return errResolveResponse(tb.String()), nil
	}

	results, pingErr := doPingCtx(ctx.Context(), dest, count, timeout, opts)
	if pingErr != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: pingErr.Error()}, nil //nolint:nilerr // operational error in Response
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(results)}, nil
}

// refusalResponse answers err as it reads. An *opererr.Error keeps its why and
// its fix, so a handler that returns one never flattens it into a prefix.
func refusalResponse(err error) *plugin.Response {
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return plugin.OperatorErrorResponse(refusal)
	}
	return errResolveResponse(err.Error())
}

func errResolveResponse(msg string) *plugin.Response {
	return &plugin.Response{Status: plugin.StatusError, Error: msg}
}

func validateUint(s, name string, lo, hi uint64) error {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str(name).Str(" ").Str(strconv.Quote(s)).Str(": not a valid number")
		return errors.New(tb.String())
	}
	if n < lo || n > hi {
		var tb textbuf.Buffer
		tb.Str(name).Str(" ").Int(int64(n)).Str(": out of range ").Int(int64(lo)).Str("..").Int(int64(hi))
		return errors.New(tb.String())
	}
	return nil
}
