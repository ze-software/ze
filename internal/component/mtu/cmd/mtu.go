// Design: docs/architecture/diagnostics/path-mtu.md -- the show mtu handler and its payload
// Related: register.go -- the RPC registration that reaches handleShowMTU

package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// envKeyReferenceAddress overrides the environment mtu reference-address leaf
// of ze-mtu-conf.yang. The config package plumbs the leaf into this key
// (envPlumbingTable, internal/component/config/apply_env.go), so one read here
// answers with the OS environment first and the config value second. The leaf
// has no YANG default: when neither names an address, referenceAddress falls
// back to the first system name server, and refuses when there is none.
const envKeyReferenceAddress = "ze.mtu.reference-address"

// The key's registration. It carries no Default, because the leaf has none:
// a hard-coded public address is unreachable from a host with no internet
// access, and every probe to it waits out its timeout.
var _ = env.MustRegister(env.EnvEntry{
	Key:         envKeyReferenceAddress,
	Type:        "string",
	Description: "Address show mtu measures beside the peers, to tell a clamped circuit from a clamped peer path; the first system name-server when unset",
})

// The keywords of `show mtu [host <address>] [exhaustive] [| recursive]`.
// `exhaustive` is the enumeration value of the search leaf in ze-mtu-cmd.yang;
// per-probe detail moved from the retired `detail` keyword onto `| recursive`.
const (
	argHost             = "host"
	argExhaustive       = "exhaustive"
	argDetail           = "detail"
	pipeOpRecursive     = "recursive"
	fixShowMTURecursive = "show mtu | recursive"
)

// The keys of the answer. Every key is kebab-case and every later phase fills
// these rather than reshaping them (docs/architecture/diagnostics/path-mtu.md,
// "The payload").
const (
	fieldStatus       = "status"
	fieldVerdict      = "verdict"
	fieldMeasurements = "measurements"
	fieldReference    = "reference"
	fieldUnderlay     = "underlay"
	fieldTunnels      = "tunnels"
	fieldCommands     = "commands"
	fieldNotes        = "notes"
	fieldCaveats      = "caveats"
	fieldSeverity     = "severity"
	fieldText         = "text"
)

// runStatus is the outcome of one run, the same four outcomes the ported
// tool's exit codes carried. The zero value is Unspecified so an unset field
// can never pass for an answer.
type runStatus uint8

const (
	runStatusUnspecified runStatus = iota
	// runStatusOK: at least one path was measured and the DF gate held.
	runStatusOK
	// runStatusNothingMeasured: no target answered a single probe.
	runStatusNothingMeasured
	// runStatusDFGateFailed: a probe the path must refuse was answered, so
	// Don't Fragment is not honored and no figure can be believed.
	runStatusDFGateFailed
)

// String answers the wire spelling of the status. It is written into the
// payload and never compared.
func (s runStatus) String() string {
	switch s {
	case runStatusOK:
		return "ok"
	case runStatusNothingMeasured:
		return "nothing-measured"
	case runStatusDFGateFailed:
		return "df-gate-failed"
	case runStatusUnspecified:
		panic("BUG: runStatus written to the payload before it was set")
	default:
		panic("BUG: runStatus written to the payload before it was set")
	}
}

// runVerdict is the run-level ladder runVerdictOf (verdict.go) applies, first
// match wins: action-needed when any tunnel is oversized or has no usable
// value, or any fault outside the tunnel table was found (a refused
// transform is one); check when any tunnel is tight or down; no-tunnels when
// no peer exists; ok otherwise, an under-utilized tunnel included. The ported
// tool's DO NOT APPLY rung has no counterpart, because the overhead is
// derived per negotiated transform rather than assumed. The zero value is
// Unspecified so an unset field can never pass for an answer.
type runVerdict uint8

const (
	runVerdictUnspecified runVerdict = iota
	runVerdictOK
	runVerdictCheck
	runVerdictActionNeeded
	runVerdictNoTunnels
)

// String answers the wire spelling of the verdict. It is written into the
// payload and never compared.
func (v runVerdict) String() string {
	switch v {
	case runVerdictOK:
		return "ok"
	case runVerdictCheck:
		return "check"
	case runVerdictActionNeeded:
		return "action-needed"
	case runVerdictNoTunnels:
		return "no-tunnels"
	case runVerdictUnspecified:
		panic("BUG: runVerdict written to the payload before it was set")
	default:
		panic("BUG: runVerdict written to the payload before it was set")
	}
}

// noteSeverity is the weight of one note. The zero value is Unspecified so an
// unset field can never pass for an answer.
type noteSeverity uint8

const (
	noteSeverityUnspecified noteSeverity = iota
	noteSeverityInfo
	noteSeverityCaution
	noteSeverityFault
)

// String answers the wire spelling of the severity. It is written into the
// payload and never compared.
func (s noteSeverity) String() string {
	switch s {
	case noteSeverityInfo:
		return "info"
	case noteSeverityCaution:
		return "caution"
	case noteSeverityFault:
		return "fault"
	case noteSeverityUnspecified:
		panic("BUG: noteSeverity written to the payload before it was set")
	default:
		panic("BUG: noteSeverity written to the payload before it was set")
	}
}

// mtuRequest is one parsed `show mtu` invocation. host is the one address to
// measure, and the zero Addr means the peers and the reference address are
// measured instead. exhaustive discards the kernel's cached path MTU and probes
// every size on the wire. detail adds
// every probe sent and every reply received to each measurement.
type mtuRequest struct {
	host       netip.Addr
	exhaustive bool
	detail     bool
}

// handleShowMTU is the RPC handler for `show mtu` (ze-mtu:show-mtu). It parses
// the request, validates the configured reference address, and answers the
// payload of one run (run.go, runMTU) over the live dependencies. The
// command is read-only: no path from here reaches a configuration write.
func handleShowMTU(cctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	req, err := parseMTUArgs(args)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error in Response
	}
	if command.HasPipeOperation(validated.PipeOperations(), pipeOpRecursive) {
		req.detail = true
	}
	instance, err := requestedInstance(cctx)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error in Response
	}
	if err := refuseTunnelsInInstance(instance, &req); err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error in Response
	}
	// Only a default run measures the reference address. A host run measures
	// the one host and routes the underlay through it, so it needs none.
	if !req.host.IsValid() {
		if _, _, refErr := referenceAddress(&liveDeps); refErr != nil {
			return &plugin.Response{Status: plugin.StatusError, Error: refErr.Error()}, nil //nolint:nilerr // operational error in Response
		}
	}
	if instance.IsDefault() {
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(runMTU(requestContext(cctx), &req, &liveDeps))}, nil
	}
	payload, err := runMTUInInstance(requestContext(cctx), instance, &req, &liveDeps)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error in Response
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(payload)}, nil
}

// requestContext is the caller's context when the transport supplied one.
// The dispatcher's tests and the wiring tests drive the handler with no
// CommandContext, and a run without a caller is not cancellable.
func requestContext(cctx *plugindispatch.CommandContext) context.Context {
	if cctx == nil {
		return context.Background()
	}
	if cctx.RequestContext == nil {
		return context.Background()
	}
	return cctx.RequestContext
}

// parseMTUArgs parses `show mtu [host <address>] [exhaustive]`. The
// dispatcher has already refused a host value the ip-address type does not
// admit, so the parse here is the second check of the pair. A token that is
// neither keyword is refused by name (with pipe guidance for the retired
// `detail` word), and so is a dash-leading value, which is an option and never
// data (ai/rules/cli.md).
func parseMTUArgs(args []string) (mtuRequest, error) {
	var req mtuRequest
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case argHost:
			if req.host.IsValid() {
				return mtuRequest{}, fmt.Errorf("mtu: duplicate keyword %q", argHost)
			}
			if i+1 >= len(args) {
				return mtuRequest{}, fmt.Errorf("mtu: %s requires an IPv4 or IPv6 address", argHost)
			}
			i++
			if strings.HasPrefix(args[i], "-") {
				return mtuRequest{}, fmt.Errorf("mtu: %q is an option, and %s takes an address", args[i], argHost)
			}
			addr, err := netip.ParseAddr(args[i])
			if err != nil {
				return mtuRequest{}, fmt.Errorf("mtu: invalid host %q: %w", args[i], err)
			}
			req.host = addr
		case argExhaustive:
			if req.exhaustive {
				return mtuRequest{}, fmt.Errorf("mtu: duplicate keyword %q", argExhaustive)
			}
			req.exhaustive = true
		case argDetail:
			return mtuRequest{}, opererr.New(
				"show mtu detail is retired",
				"per-probe detail is requested through the recursive pipe operator",
				fixShowMTURecursive,
			)
		default:
			return mtuRequest{}, fmt.Errorf("mtu: unknown argument %q; the keywords are %s <address> and %s (use | %s for per-probe detail)", args[i], argHost, argExhaustive, pipeOpRecursive)
		}
	}
	return req, nil
}

// referenceAddress answers the address and outbound source a default run
// measures beside the peers. The reference-address leaf, read through the env
// layer so the OS environment wins over the config value, comes first and uses
// system choice (auto); otherwise the first system name-server of the running
// config with a usable source-address (auto, or a non-unspecified IP matching
// the server's family) is chosen, skipping entries without one. With no
// name-server, or when none has a usable source-address, the run is refused
// before any probe is sent. A malformed reference-address leaf is refused by
// name rather than read as no reference.
func referenceAddress(deps *mtuDeps) (netip.Addr, network.SourceAddress, error) {
	if value := env.Get(envKeyReferenceAddress); value != "" {
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return netip.Addr{}, network.SourceAddress{}, fmt.Errorf("mtu: the reference address %q (environment mtu reference-address, or %s) is not an IPv4 or IPv6 address: %w\nfix: set environment mtu reference-address <ip>, or unset %s in the daemon's environment, which wins over the leaf", value, envKeyReferenceAddress, err, envKeyReferenceAddress)
		}
		return addr, network.SourceAddressAuto(), nil
	}
	servers, published := deps.nameServers()
	if !published {
		return netip.Addr{}, network.SourceAddress{}, errors.New("mtu: internal fault: the system name servers were never published in this process, because the daemon start that publishes them from the loaded config did not run, so show mtu has no default reference address\nfix: report this as a Ze bug; until then, set environment mtu reference-address <ip>")
	}
	if len(servers) == 0 {
		return netip.Addr{}, network.SourceAddress{}, opererr.New(
			"show mtu has no reference address",
			"show mtu measures one address outside the tunnels to tell a clamped circuit from a clamped peer path, and neither environment mtu reference-address nor system name-server is configured",
			"set environment mtu reference-address <ip>, or set system name-server <ip> source-address auto",
		)
	}
	for _, entry := range servers {
		addr, err := netip.ParseAddr(entry.Address)
		if err != nil {
			continue
		}
		src, err := network.ParseSourceAddress(entry.SourceAddress)
		if err != nil {
			continue
		}
		if src.IsListener() {
			continue
		}
		if err := network.CheckSourceFamily(src, addr.Unmap().String()); err != nil {
			continue
		}
		return addr, src, nil
	}
	return netip.Addr{}, network.SourceAddress{}, opererr.New(
		"show mtu has no reference address: no system name-server has a usable source-address",
		"Ze sends to a name server only from the source written on its entry",
		"set system name-server "+servers[0].Address+" source-address auto, or set environment mtu reference-address <address>",
	)
}
