// Design: docs/architecture/iface/netlink-monitor.md -- netlink monitor handler registration
// Related: interface_rate.go -- existing streaming monitor handler in iface/cmd

package cmd

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/textbuf"
)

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

// netlinkGroupFromArgs parses and validates the requested netlink multicast group.
// No argument selects the "all" group.
func netlinkGroupFromArgs(args []string) (string, error) {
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

	pluginserver.RegisterStreamingHandler(cmdMonitorSystemNetlink, pluginserver.OneShotStreamingOnly, streamNetlinkMonitor)
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-iface:monitor-system-netlink",
			Handler:    pluginserver.StreamingOnlyRPC,
		},
	)
}
