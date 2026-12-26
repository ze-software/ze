// Design: docs/guide/command-reference.md -- `show neighbor` / `show arp`.
// Owned by the iface component: both read the kernel neighbor table (IPv4 ARP
// + IPv6 ND) through the iface backend (iface.ListNeighbors). `show arp` is the
// IPv4 shortcut for `show neighbor | limit family ipv4`. See ai/rules/plugins.md
// and docs/architecture/cli/command-namespacing.md (object-rooted commands).

package cmd

import (
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cmdShowNeighbor = "show neighbor"
	cmdShowArp      = "show arp"

	limitKeyFamily  = "family"
	fixShowNeighbor = "show neighbor | limit family ipv4"
	// fixShowNeighborIPv6 is the IPv6 view `show arp` cannot give.
	fixShowNeighborIPv6 = "show neighbor | limit family ipv6"
)

// neighborFamilyChoices lists every family word iface.ParseNeighborFamily
// accepts, read from its table so the description never names fewer or more
// words.
var neighborFamilyChoices = strings.Join(iface.NeighborFamilyTokens(), ", ")

func init() {
	neighborCols := command.ColumnOrder{fieldAddress, fieldMACAddress, fieldDevice, limitKeyFamily, fieldState}

	command.RegisterShape([]string{cmdShowNeighbor}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowNeighbor}, neighborCols)
	command.RegisterAddressFields([]string{cmdShowNeighbor}, fieldAddress)
	command.RegisterPipeFilters([]string{cmdShowNeighbor},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow neighbors by address family (" + neighborFamilyChoices + ")",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyFamily},
			KeyKinds:    map[string]string{limitKeyFamily: valueKindNeighborFamily},
		},
	)
	// One word after the command is the family it narrows to
	// (`show neighbor ipv6` runs as `show neighbor | limit family ipv6`); the
	// dispatcher rewrites it and refuses any other word.
	command.RegisterDefaultSelector([]string{cmdShowNeighbor}, command.SelectByKey(limitKeyFamily))

	command.RegisterShape([]string{cmdShowArp}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowArp}, neighborCols)
	command.RegisterAddressFields([]string{cmdShowArp}, fieldAddress)

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-iface:show-neighbor",
			Handler:    handleShowNeighbor,
		},
		plugindispatch.RPCRegistration{
			WireMethod: "ze-iface:show-arp",
			Handler:    handleShowArp,
		},
	)
}

// handleShowNeighbor returns the kernel neighbor table (IPv4 ARP + IPv6 ND)
// via the iface component's active backend. Narrow by address family via
// `| limit family <ipv4|ipv6|any|all>`. It reads pipes only: the dispatcher
// rewrites a word typed after the command into `| limit family`, refuses any
// other, and judges the family by its neighbor-family kind before this runs.
func handleShowNeighbor(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	families := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyFamily)
	if len(families) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show neighbor: multiple limit family filters are not supported",
			"show neighbor narrows to one address family at a time",
			fixShowNeighbor,
		)), nil
	}

	family := iface.NeighborFamilyAny
	if len(families) == 1 {
		f, ok := iface.ParseNeighborFamily(families[0])
		// The neighbor-family kind reads the same table, so a value it
		// accepted that this refuses is a Ze defect, never an operator's.
		// The operator still reads it, so its fix is the unfiltered table,
		// which never reaches the family parser that refused the value.
		if !ok {
			var tb textbuf.Buffer
			tb.Str("show neighbor: the family ").Quoted(families[0]).
				Str(" passed the family check, but the neighbor table cannot read it")
			return nil, opererr.New(
				tb.String(),
				"this is a Ze defect: the family check and the neighbor table must accept the same names. "+
					"show neighbor with no family filter shows every family",
				cmdShowNeighbor,
			)
		}
		family = f
	}
	return neighborResponse(family)
}

// handleShowArp is the IPv4 shortcut for `show neighbor | limit family ipv4`.
// ARP is an IPv4 protocol, so this view never shows IPv6 ND entries; use
// `show neighbor` for both families or `show neighbor | limit family ipv6` for
// ND. It takes no argument.
func handleShowArp(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show arp: unexpected argument",
			"show arp shows the IPv4 table and takes no argument; show neighbor shows IPv6 ND",
			fixShowNeighborIPv6,
		)), nil
	}
	return neighborResponse(iface.NeighborFamilyIPv4)
}

// neighborResponse dumps the kernel neighbor table for the given family and
// wraps it under the single `neighbors` key so `| table` renders a columnar
// view and `| count` returns the entry count.
func neighborResponse(family int) (*plugin.Response, error) {
	neighbors, err := iface.ListNeighbors(family)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error via Response
	}
	if neighbors == nil {
		neighbors = []iface.NeighborInfo{}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"neighbors": neighbors,
		},
	}, nil
}
