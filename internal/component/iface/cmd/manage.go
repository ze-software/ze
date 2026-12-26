// Design: docs/features/interfaces.md -- Interface management RPC handlers
// Related: cmd.go -- Interface RPC registration

package cmd

import (
	"errors"
	"regexp"
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The leaves of ze-iface-cmd.yang whose value follows the command. A client that
// names its parameters sends the leaf's name in front of the value, so a handler
// reads both forms through CommandContext.ArgsOrSelector.
const (
	leafPrefix = "prefix"
	leafVID    = "vid"
	leafPeer   = "peer"
)

// usageRefusal refuses a line that reached its handler with no interface name in
// the place the command reads it, or with no value for it. form is the command as
// its usage shows it.
//
// A handler reads the name from that place alone (CommandContext.Selector). An
// authorization entry such as `create interface name eth0` is compared with the text of
// the line, so a name read from another place would pass it.
func usageRefusal(form string) (*plugin.Response, error) {
	var problem textbuf.Buffer
	return plugin.OperatorErrorResponse(opererr.New(problem.Str("usage: ").Str(form).String(),
		"The line does not give every value of this command in its place, so nothing was changed", form)), nil
}

func handleCreateTyped(ctx *plugindispatch.CommandContext, ifType string, create func(string) error) (*plugin.Response, error) {
	name := ctx.Selector("name")
	if name == "" {
		var tb textbuf.Buffer
		return usageRefusal(tb.Str("create interface ").Str(ifType).Str(" name <name>").String())
	}
	var tb textbuf.Buffer
	if info, _ := iface.GetLink(name); info != nil {
		if info.Type != ifType {
			return errResp(tb.Str("interface ").Str(name).Str(" exists with type ").Str(info.Type).Str(", not ").Str(ifType).String())
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldMessage: tb.Reset().Str("interface ").Str(name).Str(" already exists").String(), "created": false},
		}, nil
	}
	if err := create(name); err != nil {
		return errResp(err.Error())
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldMessage: tb.Reset().Str("created ").Str(ifType).Str(" interface ").Str(name).String(), "created": true},
	}, nil
}

func handleCreateDummy(ctx *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
	return handleCreateTyped(ctx, "dummy", iface.CreateDummy)
}

// ifTypeVeth is the InterfaceInfo.Type string a veth device reports
// (internal/component/iface/discover.go TypeVeth).
const ifTypeVeth = "veth"

// handleCreateVeth creates a veth PAIR. It routes through handleCreateTyped so it
// reports Data["created"] exactly like the dummy and bridge handlers do: every
// creation handler is a candidate ensure-exists parent, and a handler that stays
// silent about creation would make rollback undecidable (see wasCreated in
// internal/component/plugin/server/ensure.go, which now rejects such a response
// rather than reading the missing key as "not created").
//
// The peer name is closed over rather than passed as a second create argument
// because handleCreateTyped owns the exists/type-conflict/report shape and only
// varies by the name-keyed constructor.
func handleCreateVeth(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := ctx.ArgsOrSelector(validated.Tokens(), leafPeer)
	if ctx.Selector("name") == "" || len(args) == 0 {
		return usageRefusal("create interface veth name <name> <peer>")
	}
	peer := args[0]
	return handleCreateTyped(ctx, ifTypeVeth, func(name string) error {
		return iface.CreateVeth(name, peer)
	})
}

func handleCreateBridge(ctx *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
	return handleCreateTyped(ctx, "bridge", iface.CreateBridge)
}

func handleDelete(ctx *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
	name := ctx.Selector("name")
	if name == "" {
		return usageRefusal("delete interface name <name>")
	}
	if err := iface.DeleteInterface(name); err != nil {
		return errResp(err.Error())
	}
	var tb textbuf.Buffer
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldMessage: tb.Str("deleted interface ").Str(name).String()},
	}, nil
}

func handleAddrAdd(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := ctx.ArgsOrSelector(validated.Tokens(), leafPrefix)
	name := ctx.Selector("name")
	if name == "" || len(args) == 0 {
		return usageRefusal("create interface name <name> address <prefix>")
	}
	prefix := args[0]
	if err := iface.AddAddress(name, prefix); err != nil {
		return errResp(err.Error())
	}
	var tb textbuf.Buffer
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldMessage: tb.Str("added ").Str(prefix).Str(" to ").Str(name).String()},
	}, nil
}

func handleAddrDel(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := ctx.ArgsOrSelector(validated.Tokens(), leafPrefix)
	name := ctx.Selector("name")
	if name == "" || len(args) == 0 {
		return usageRefusal("delete interface name <name> address <prefix>")
	}
	prefix := args[0]
	if err := iface.RemoveAddress(name, prefix); err != nil {
		return errResp(err.Error())
	}
	var tb textbuf.Buffer
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldMessage: tb.Str("removed ").Str(prefix).Str(" from ").Str(name).String()},
	}, nil
}

// parseVID reads the VLAN ID token of `create interface name <name> unit <vid>` and
// `delete interface name <name> unit <vid>`.
//
// The bound, 1 to 4094, is stated ONCE, by the `vid` leaf of ze-iface-cmd.yang
// and of the two rpcs in ze-iface-api.yang, and the dispatcher refuses a value
// outside it before the handler runs (command.ValidateArgs,
// internal/component/plugin/server/command.go). Dispatch is the one path that
// hands a handler its args, so no second range check lives here: the parse
// only normalizes the spelling, so that "0100" and "100" both name <name>.100.
func parseVID(token string) (int, error) {
	vid, err := strconv.Atoi(token)
	if err != nil {
		var tb textbuf.Buffer
		return 0, errors.New(tb.Str("invalid VLAN ID ").Str(token).Str(": ").Str(err.Error()).String())
	}
	return vid, nil
}

func handleUnitAdd(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := ctx.ArgsOrSelector(validated.Tokens(), leafVID)
	name := ctx.Selector("name")
	if name == "" || len(args) == 0 {
		return usageRefusal("create interface name <name> unit <vid>")
	}
	vid, parseErr := parseVID(args[0])
	if parseErr != nil {
		return errResp(parseErr.Error())
	}
	if err := iface.CreateVLAN(name, vid); err != nil {
		return errResp(err.Error())
	}
	var bData textbuf.Buffer
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldMessage: bData.Reset().Str("created unit ").Str(name).Byte('.').Int(int64(vid)).String()},
	}, nil
}

func handleUnitDel(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := ctx.ArgsOrSelector(validated.Tokens(), leafVID)
	name := ctx.Selector("name")
	if name == "" || len(args) == 0 {
		return usageRefusal("delete interface name <name> unit <vid>")
	}
	vid, parseErr := parseVID(args[0])
	if parseErr != nil {
		return errResp(parseErr.Error())
	}
	var bName textbuf.Buffer
	subName := bName.Reset().Str(name).Byte('.').Int(int64(vid)).String()
	if err := iface.DeleteInterface(subName); err != nil {
		return errResp(err.Error())
	}
	var bMsg textbuf.Buffer
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldMessage: bMsg.Reset().Str("deleted unit ").Str(name).Byte('.').Int(int64(vid)).String()},
	}, nil
}

// MTU bounds per Linux (net/core/dev.c MTU checks): IPv6 requires 1280+,
// but link-layer minimum is 68 (IPv4 minimum). Maximum is IP_MAX_MTU (65535).
// Names MTUMin/MTUMax are used so callers can cite the bound in errors.
const (
	// MTUMin is the smallest MTU we accept. 68 is the IPv4 minimum from
	// RFC 791; kernels reject lower values for IPv4 interfaces.
	MTUMin = 68
	// MTUMax is the largest MTU representable in the 16-bit uint link
	// attribute (IP_MAX_MTU in the kernel).
	MTUMax = 65535
)

// macAddressRegexp matches the canonical xx:xx:xx:xx:xx:xx MAC form.
// Duplicates internal/component/config/validators.go macPattern intentionally
// to avoid pulling the validators package (and its YANG dependency chain)
// into the iface/cmd package; the two sites should be kept in sync if
// the accepted MAC format changes.
var macAddressRegexp = regexp.MustCompile(`^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$`)

// IsValidMACAddress reports whether s is a canonical colon-separated
// 48-bit MAC address ("xx:xx:xx:xx:xx:xx", hex, case-insensitive).
// Exposed so the offline CLI (internal/component/iface/cli) validates input
// with the same rule as config validation.
func IsValidMACAddress(s string) bool {
	return macAddressRegexp.MatchString(s)
}
