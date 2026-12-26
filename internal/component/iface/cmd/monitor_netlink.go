// Design: docs/architecture/iface/netlink-monitor.md -- netlink monitor handler registration
// Related: interface_rate.go -- existing streaming monitor handler in iface/cmd

package cmd

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The group words of `monitor system netlink`, each a multicast group to join.
// enumeration: yang ze-iface-monitor-cmd/monitor/system/netlink/group/group
const (
	netlinkGroupRoute   = "route"
	netlinkGroupLink    = "link"
	netlinkGroupAddress = "address"
	netlinkGroupAll     = "all"
)

// netlinkGroups is the canonical list of accepted netlink monitor groups.
// Every "valid: ..." message derives from it (ai/rules/evidence.md).
var netlinkGroups = []string{netlinkGroupRoute, netlinkGroupLink, netlinkGroupAddress, netlinkGroupAll}

var errUnknownNetlinkGroup = newUnknownNetlinkGroupError()

func newUnknownNetlinkGroupError() error {
	var tb textbuf.Buffer
	tb.Str("unknown netlink group (valid: ").Join(netlinkGroups, ", ").Byte(')')
	return errors.New(tb.String())
}

// netlinkGroupFromArgs answers the requested netlink multicast group from the
// judged tokens. The word is the one of the command's `group` choice
// (ze-iface-monitor-cmd.yang), which the tail judgment claims without regard
// to case and keeps as a token: a choice group's leaf belongs to the group, so
// the word is never bound to a leaf. Any other word is refused by that
// judgment before the stream starts. No word selects the "all" group. The
// refusal of an unknown word stays because a word outside the set would
// subscribe to nothing and stream nothing, with no error to say so. A second
// word is refused here: the judgment claims every word of the choice, so
// `route link` reaches this parser, and reading only the first word would
// drop the second without a word to the operator.
func netlinkGroupFromArgs(args []string) (string, error) {
	if len(args) > 1 {
		var what, fix textbuf.Buffer
		what.Str(cmdMonitorSystemNetlink).Byte(' ').Join(args, " ").Str(" names ").Int(int64(len(args))).Str(" netlink groups")
		fix.Str(cmdMonitorSystemNetlink).Byte(' ').Str(netlinkGroupAll)
		return "", opererr.New(
			what.String(),
			"the command streams one netlink group, and the group all streams every one of them",
			fix.String(),
		)
	}
	group := netlinkGroupAll
	if len(args) > 0 {
		group = strings.ToLower(args[0])
	}
	if !slices.Contains(netlinkGroups, group) {
		return "", errUnknownNetlinkGroup
	}
	return group, nil
}

const cmdMonitorSystemNetlink = "monitor system netlink"

func init() {
	command.RegisterShape([]string{cmdMonitorSystemNetlink}, command.ShapeTab)
	command.RegisterColumns([]string{cmdMonitorSystemNetlink}, command.ColumnOrder{
		"timestamp", "type", "action", fieldInterface, limitKeyPrefix, "gateway", fieldAddress,
		"state", "mtu", "mac", "table", fieldProtocol, "scope", "priority",
		fieldInterfaceIndex, "loopback",
	})
	command.RegisterAddressFields([]string{cmdMonitorSystemNetlink}, limitKeyPrefix, "gateway", fieldAddress)

	plugindispatch.RegisterStreamingHandler(cmdMonitorSystemNetlink, plugindispatch.OneShotStreamingOnly, streamNetlinkMonitor)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-iface:monitor-system-netlink",
			Handler:    plugindispatch.StreamingOnlyRPC,
		},
	)
}
