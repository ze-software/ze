// Design: docs/architecture/firewall/backend-command-dispatch.md -- VPP dataplane trace handlers

package ifacevpp

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
)

// What `show vpp trace start` captures when it names no node and no packets, and
// the most one trace holds: the bounds ze-vpp-cmd.yang declares.
const (
	defaultTraceNode  = "dpdk-input"
	defaultTraceCount = 100
	maxTraceCount     = 10000
)

// traceStart arms the VPP trace. It is a variable so a test can read the node
// and the count a typed command arms, with no VPP running.
var traceStart = vppcomp.TraceStart

// parseTraceStart reads `[node <node>] [packets <n>]`, the keyword leaves of
// show vpp trace start. A value it cannot use is refused, never replaced by a
// default, so the capture is the one the operator typed.
func parseTraceStart(args []string) (string, int, *opererr.Error) {
	const grammar = "the command takes node and packets, each followed by its value"
	node, count := defaultTraceNode, defaultTraceCount
	for i := 0; i < len(args); i += 2 {
		if i+1 == len(args) {
			return "", 0, opererr.New("show vpp trace start holds a word with no value: "+args[i], grammar,
				"show vpp trace start node dpdk-input packets 100")
		}
		value := args[i+1]
		switch args[i] {
		case "node":
			if !validNodeName.MatchString(value) {
				return "", 0, opererr.New("invalid node name: "+value,
					"a VPP graph node name holds only letters, digits, - and _",
					"show vpp trace start node dpdk-input")
			}
			node = value
		case "packets":
			refusal := opererr.New("invalid packets: "+value,
				"one trace captures 1 to 10000 packets",
				"show vpp trace start node "+node+" packets 100")
			n, err := strconv.Atoi(value)
			if err != nil {
				return "", 0, refusal
			}
			if n < 1 {
				return "", 0, refusal
			}
			if n > maxTraceCount {
				return "", 0, refusal
			}
			count = n
		default:
			return "", 0, opererr.New("show vpp trace start does not take "+args[i], grammar,
				"show vpp trace start node dpdk-input packets 100")
		}
	}
	return node, count, nil
}

// Keys in the plugin.Map payload the trace and runtime handlers return: the
// vppctl command that was run, and what it printed.
const (
	fieldCommand = "command"
	fieldOutput  = "output"
)

var validNodeName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func init() {
	vppShowCommands := []string{
		"show vpp runtime",
		"show vpp trace start",
		"show vpp trace show",
		"show vpp trace clear",
	}
	command.RegisterShape(vppShowCommands, command.ShapeDoc)
	command.RegisterAddressFields(vppShowCommands)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:show-vpp-trace-start", Handler: handleVPPTraceStart},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:show-vpp-trace-show", Handler: handleVPPTraceShow},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:show-vpp-trace-clear", Handler: handleVPPTraceClear},
		plugindispatch.RPCRegistration{WireMethod: "ze-iface:show-vpp-runtime", Handler: handleVPPRuntime},
	)
}

func handleVPPTraceStart(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	inputNode, count, fault := parseTraceStart(validated.Tokens())
	if fault != nil {
		return plugin.OperatorErrorResponse(fault), nil
	}
	output, err := traceStart(inputNode, count)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldCommand: "trace add " + inputNode,
			"count":      count,
			fieldOutput:  strings.TrimSpace(output),
			"input-node": inputNode,
		},
	}, nil
}

func handleVPPTraceShow(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	output, err := vppcomp.TraceShow()
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error
	}
	lines := strings.Count(output, "\n")
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldCommand: "show trace",
			fieldOutput:  strings.TrimSpace(output),
			"lines":      lines,
		},
	}, nil
}

func handleVPPTraceClear(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	output, err := vppcomp.TraceClear()
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldCommand: "clear trace",
			fieldOutput:  strings.TrimSpace(output),
		},
	}, nil
}

func handleVPPRuntime(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	output, err := vppcomp.ShowRuntime()
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error
	}
	lines := strings.Count(output, "\n")
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldCommand: "show runtime",
			fieldOutput:  strings.TrimSpace(output),
			"lines":      lines,
		},
	}, nil
}
