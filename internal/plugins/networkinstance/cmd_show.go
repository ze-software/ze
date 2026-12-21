// Design: docs/architecture/cli/command-namespacing.md -- show network instance
// Related: yang/ze-network-instance-cmd.yang -- the command's node
// Related: register.go -- plugin registration sharing commandDecls and pipeDecls

package networkinstance

import (
	"errors"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	cmdShowNetworkInstance  = "show network instance"
	wireShowNetworkInstance = "ze-networkinstance:show-instance"

	pipeOpLimit = "limit"
	pipeArgText = "text"

	limitKeyName  = "name"
	limitKeyTable = "table"

	colName    = "name"
	colTableID = "table-id"
	colState   = "state"

	// stateActive is the one state an instance has: Ze runs every instance it
	// accepts.
	stateActive = "active"

	fixShowLimit = cmdShowNetworkInstance + " | limit name " + ni.DefaultName

	// heldListed bounds the names or tables a refusal lists.
	heldListed = 16
)

// showNetworkInstanceRow is one row of `show network instance`.
type showNetworkInstanceRow struct {
	Name    string `json:"name"`
	TableID uint32 `json:"table-id"`
	State   string `json:"state"`
}

// commandDecls declares the commands this plugin serves. registry.Registration
// and sdk.Registration share it, so the two declarations stay equal.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{{
		Name:            cmdShowNetworkInstance,
		Shape:           rpc.AnswerTypeTable,
		Columns:         []string{colName, colTableID, colState},
		DefaultSelector: limitKeyName,
		Examples: []sdk.CommandExampleDecl{
			{Command: cmdShowNetworkInstance, Summary: "Show every network instance"},
			{Command: cmdShowNetworkInstance + " | limit name default", Summary: "Show one network instance by name"},
			{Command: cmdShowNetworkInstance + " | limit table 254", Summary: "Show the network instance of a kernel table"},
		},
	}}
}

// pipeDecls declares the pipe operations of `show network instance`.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{{
		Command:     cmdShowNetworkInstance,
		Name:        pipeOpLimit,
		Description: "Narrow network instances by name or kernel table ID",
		Argument:    pipeArgText,
		Keys:        []string{limitKeyName, limitKeyTable},
		KeyValues: []rpc.KeyValueDecl{
			{Key: limitKeyName, Kind: command.ValueKindName},
			{Key: limitKeyTable, Kind: command.ValueKindUnsignedID},
		},
	}}
}

// forwardShowNetworkInstance answers `show network instance`. The running
// plugin answers it. A config with no `network` block runs no such plugin, and
// that router still has the default instance, so the same handler then answers
// here with no named instance.
func forwardShowNetworkInstance(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"network-instance: dispatcher unavailable",
			"command context holds no dispatcher",
			"ze show doctor",
		)), nil
	}
	if d.Registry().Lookup(cmdShowNetworkInstance) != nil {
		return d.ForwardToPlugin(ctx, cmdShowNetworkInstance, nil, ctx.PeerSelector())
	}
	operations := ctx.PipeOperations()
	pipe := make([]sdk.PipeOperation, 0, len(operations))
	for _, operation := range operations {
		pipe = append(pipe, sdk.PipeOperation(operation))
	}
	rows, err := handleShowNetworkInstance(nil, pipe)
	if err != nil {
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(refusal), nil
		}
		return nil, err
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Slice[showNetworkInstanceRow](rows)}, nil
}

// handleCommand answers a command the engine sent to the running plugin.
func handleCommand(registry *ni.Registry, cmdName string, pipe []sdk.PipeOperation) (string, any, error) {
	if cmdName != cmdShowNetworkInstance {
		var problem textbuf.Buffer
		problem.Str("network-instance: unknown command ").Quoted(cmdName)
		return rpc.StatusError, nil, opererr.New(problem.String(),
			"network-instance does not implement that command", cmdShowNetworkInstance)
	}
	rows, err := handleShowNetworkInstance(registry, pipe)
	if err != nil {
		return rpc.StatusError, nil, err
	}
	return rpc.StatusDone, rows, nil
}

// handleShowNetworkInstance answers the rows of `show network instance`, for
// the running plugin and for a router that does not run it. A nil registry
// holds the default instance alone.
//
// A name or a table no instance has is refused. A name and a table that belong
// to two different instances answer an empty list.
func handleShowNetworkInstance(registry *ni.Registry, pipe []sdk.PipeOperation) ([]showNetworkInstanceRow, error) {
	filter, err := parseShowFilter(pipe)
	if err != nil {
		return nil, err
	}
	instances := registry.Instances()
	if err := refuseUnknownInstance(instances, filter); err != nil {
		return nil, err
	}
	if err := refuseUnknownTable(instances, filter); err != nil {
		return nil, err
	}
	rows := make([]showNetworkInstanceRow, 0, len(instances))
	for i := range instances {
		if !filter.admits(&instances[i]) {
			continue
		}
		rows = append(rows, showNetworkInstanceRow{
			Name:    instances[i].Name,
			TableID: instances[i].TableID,
			State:   stateActive,
		})
	}
	return rows, nil
}

// showFilter holds the `| limit` values of one command. byTable says a table
// was given, because table 0 is a value an operator can type.
type showFilter struct {
	name    string
	table   uint32
	byTable bool
}

func (f showFilter) admits(instance *ni.Instance) bool {
	if f.name != "" && instance.Name != f.name {
		return false
	}
	return !f.byTable || instance.TableID == f.table
}

func parseShowFilter(pipe []sdk.PipeOperation) (showFilter, error) {
	var filter showFilter
	for _, operation := range pipe {
		if !strings.EqualFold(operation.Name, pipeOpLimit) {
			return showFilter{}, pipeRefusal("unsupported pipe operation", operation.Name, "the command supports | limit name and | limit table")
		}
		if len(operation.Args) != 2 {
			return showFilter{}, opererr.New(cmdShowNetworkInstance+": limit needs a key and a value",
				"the keys are name and table", fixShowLimit)
		}
		value := operation.Args[1]
		switch key := strings.ToLower(operation.Args[0]); key {
		case limitKeyName:
			if value == "" {
				return showFilter{}, opererr.New(cmdShowNetworkInstance+": limit name has an empty value",
					"every network instance has a name", fixShowLimit)
			}
			if filter.name != "" {
				return showFilter{}, repeatedKeyRefusal(key)
			}
			filter.name = value
		case limitKeyTable:
			if filter.byTable {
				return showFilter{}, repeatedKeyRefusal(key)
			}
			table, err := strconv.ParseUint(value, 10, 32)
			if err != nil {
				return showFilter{}, pipeRefusal("not a table ID", value, "a kernel table ID is a number from 0 to 4294967295")
			}
			filter.table = uint32(table)
			filter.byTable = true
		default:
			return showFilter{}, pipeRefusal("unknown limit key", key, "the keys are name and table")
		}
	}
	return filter, nil
}

func pipeRefusal(what, typed, why string) error {
	var problem textbuf.Buffer
	problem.Str(cmdShowNetworkInstance).Str(": ").Str(what).Byte(' ').Quoted(typed)
	return opererr.New(problem.String(), why, fixShowLimit)
}

func repeatedKeyRefusal(key string) error {
	return pipeRefusal("repeated limit key", key, "each key takes one value")
}

// refuseUnknownInstance refuses a `| limit name` value no instance has.
func refuseUnknownInstance(instances []ni.Instance, filter showFilter) error {
	if filter.name == "" {
		return nil
	}
	held := make([]string, 0, len(instances))
	for i := range instances {
		if instances[i].Name == filter.name {
			return nil
		}
		held = append(held, instances[i].Name)
	}
	var problem, why textbuf.Buffer
	problem.Str(cmdShowNetworkInstance).Str(": no network instance is named ").Quoted(filter.name)
	why.Str("the network instances are ")
	writeHeld(&why, held)
	return opererr.New(problem.String(), why.String(), cmdShowNetworkInstance)
}

// refuseUnknownTable refuses a `| limit table` value no instance has.
func refuseUnknownTable(instances []ni.Instance, filter showFilter) error {
	if !filter.byTable {
		return nil
	}
	held := make([]string, 0, len(instances))
	for i := range instances {
		if instances[i].TableID == filter.table {
			return nil
		}
		var id textbuf.Buffer
		held = append(held, id.Uint32(instances[i].TableID).String())
	}
	var problem, why textbuf.Buffer
	problem.Str(cmdShowNetworkInstance).Str(": no network instance uses table ").Uint32(filter.table)
	why.Str("the tables of the network instances are ")
	writeHeld(&why, held)
	return opererr.New(problem.String(), why.String(), cmdShowNetworkInstance)
}

// writeHeld writes at most heldListed values, in the order given, then the
// count of the rest.
func writeHeld(b *textbuf.Buffer, values []string) {
	b.Join(values[:min(len(values), heldListed)], ", ")
	if len(values) > heldListed {
		b.Str(" and ").Int(int64(len(values) - heldListed)).Str(" more")
	}
}
