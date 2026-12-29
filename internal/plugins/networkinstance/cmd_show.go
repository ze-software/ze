// Design: docs/architecture/cli/command-namespacing.md -- show network instance
// Related: yang/ze-network-instance-cmd.yang -- the command's node
// Related: register.go -- plugin registration sharing commandDecls and pipeDecls

package networkinstance

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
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

	colName       = "name"
	colTableID    = "table-id"
	colState      = "state"
	colInterfaces = "interfaces"

	// stateActive is the state of the default instance, and of a named one whose
	// device the kernel has with the configured table.
	stateActive = "active"
	// stateFailed is the state of a named instance whose device is missing or has
	// another table.
	stateFailed = "failed"

	vppBackendName = "vpp"

	fixShowLimit = cmdShowNetworkInstance + " | limit name " + ni.DefaultName

	// heldListed bounds the names or tables a refusal lists.
	heldListed = 16
)

// showNetworkInstanceRow is one row of `show network instance`. Interfaces is
// never nil, so an instance with none answers an empty list. L3VPN fields
// appear only when configured on that instance.
type showNetworkInstanceRow struct {
	Name               string   `json:"name"`
	TableID            uint32   `json:"table-id"`
	State              string   `json:"state"`
	Interfaces         []string `json:"interfaces"`
	RouteDistinguisher string   `json:"route-distinguisher,omitempty"`
	RouteTargetImport  []string `json:"route-target-import,omitempty"`
	RouteTargetExport  []string `json:"route-target-export,omitempty"`
	RouteTargetAllowCE []string `json:"route-target-allow-ce,omitempty"`
}

// instanceView is what `show network instance` reads of one config. The zero
// value is the default instance alone, with no interface. Nothing changes a
// view once newInstanceView made it.
type instanceView struct {
	// instances holds the named instances, and nil holds none.
	instances *ni.Registry
	// unassigned lists the configured interfaces in no named instance, sorted.
	unassigned []string
	// devices maps each configured interface to its kernel device.
	devices map[string]ni.InterfaceDevice
	// l3vpn holds optional RD/RT policies keyed by canonical instance name.
	l3vpn map[string]ni.InstanceL3VPN
	// kernel reads the links of the kernel. It MUST be set when instances holds a
	// named instance, and nothing calls it otherwise.
	kernel kernelReader
	// only is the one instance the command runs in, and "" for all of them. The
	// answer and each refusal then say nothing of another instance.
	only string
}

// in answers v for a command that runs in the network instance named name, and v
// itself for "".
func (v instanceView) in(name string) instanceView {
	v.only = name
	return v
}

// heldInstances answers the instances of held that a command running in the
// instance named only can speak of: that one alone, and all of them for "".
func heldInstances(held []ni.Instance, only string) ([]ni.Instance, error) {
	if only == "" {
		return held, nil
	}
	at := slices.IndexFunc(held, func(instance ni.Instance) bool { return instance.Name == only })
	if at < 0 {
		var problem textbuf.Buffer
		problem.Str(cmdShowNetworkInstance).Str(": no network instance is named ").Quoted(only)
		return nil, opererr.New(problem.String(), "the running configuration has no instance of that name", "ze show doctor")
	}
	return held[at : at+1], nil
}

// newInstanceView reads the interfaces of root, the config that declares
// instances, in Tree.ToPluginMap form.
func newInstanceView(instances *ni.Registry, root map[string]any) (instanceView, error) {
	kinds, err := interfaceKinds()
	if err != nil {
		return instanceView{}, opererr.Wrap(err, "the interfaces of the network instances could not be read",
			"the compiled interface schema is unavailable", "ze doctor")
	}
	l3vpn, err := ni.ParseL3VPNMap(root)
	if err != nil {
		return instanceView{}, err
	}
	return instanceView{
		instances:  instances,
		unassigned: ni.UnassignedInterfaces(instances, root, kinds),
		devices:    ni.InterfaceDevices(root, kinds),
		l3vpn:      l3vpn,
		kernel:     readKernelLinks,
	}, nil
}

// commandDecls declares the commands this plugin serves. registry.Registration
// and sdk.Registration share it, so the two declarations stay equal.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{{
		Name: cmdShowNetworkInstance,
		// In one instance, the answer is the row of that instance alone.
		Instance:        true,
		Shape:           rpc.AnswerTypeTable,
		Columns:         []string{colName, colTableID, colState, colInterfaces},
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
// that router still has the default instance, so showWithoutPlugin then answers
// here from the running config.
func forwardShowNetworkInstance(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"network-instance: dispatcher unavailable",
			"command context holds no dispatcher",
			"ze show doctor",
		)), nil
	}
	if d.Registry().Lookup(cmdShowNetworkInstance) != nil {
		if iface.ActiveBackendName() == vppBackendName {
			operations := ctx.PipeOperations()
			pipe := make([]sdk.PipeOperation, 0, len(operations))
			for _, operation := range operations {
				pipe = append(pipe, sdk.PipeOperation(operation))
			}
			rows, err := showOnVPP(ctx, pipe)
			if err != nil {
				if refusal, ok := errors.AsType[*opererr.Error](err); ok {
					return plugin.OperatorErrorResponse(refusal), nil
				}
				return nil, err
			}
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Slice[showNetworkInstanceRow](rows)}, nil
		}
		return d.ForwardToPlugin(ctx, cmdShowNetworkInstance, nil, ctx.PeerSelector())
	}
	operations := ctx.PipeOperations()
	pipe := make([]sdk.PipeOperation, 0, len(operations))
	for _, operation := range operations {
		pipe = append(pipe, sdk.PipeOperation(operation))
	}
	rows, err := showWithoutPlugin(ctx, pipe)
	if err != nil {
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(refusal), nil
		}
		return nil, err
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Slice[showNetworkInstanceRow](rows)}, nil
}

// showWithoutPlugin answers the rows of a process that runs no network-instance
// plugin. A daemon reads its running config. When that config names an instance
// the plugin has stopped, so the command is refused: a row of default alone would
// say that the router has no other instance.
//
// With no reactor the process is `ze start --web-only`, because a daemon always
// has one. No router runs there, so no interface is in the default instance.
func showWithoutPlugin(ctx *plugindispatch.CommandContext, pipe []sdk.PipeOperation) ([]showNetworkInstanceRow, error) {
	const unavailable = cmdShowNetworkInstance + ": the interfaces of the router could not be read"
	lifecycle := ctx.Reactor()
	if lifecycle == nil {
		return instanceView{}.in(ctx.Instance).rows(pipe)
	}
	tree := lifecycle.GetConfigTree()
	if tree == nil {
		return nil, opererr.New(unavailable, "the daemon holds no running config", "ze show doctor")
	}
	running := config.ActiveConfigMap(tree)
	if use := namedInstanceInUse(running); use.InUse {
		if ctx.Instance != "" {
			// The path in the config can name another instance.
			return nil, opererr.New("plugin "+pluginName+" is not running, so the instance cannot be shown",
				"only the plugin can answer for a network instance", "ze show doctor")
		}
		return nil, opererr.New("plugin "+pluginName+" is not running, so the instances cannot be shown",
			"the running config has "+use.ConfigPath+", and only the plugin can answer for a named instance", "ze show doctor")
	}
	view, err := newInstanceView(nil, running)
	if err != nil {
		return nil, err
	}
	return view.in(ctx.Instance).rows(pipe)
}

// handleCommand answers a command the engine sent to the running plugin.
func (v instanceView) handleCommand(cmdName string, pipe []sdk.PipeOperation) (string, any, error) {
	if cmdName != cmdShowNetworkInstance {
		var problem textbuf.Buffer
		problem.Str("network-instance: unknown command ").Quoted(cmdName)
		return rpc.StatusError, nil, opererr.New(problem.String(),
			"network-instance does not implement that command", cmdShowNetworkInstance)
	}
	rows, err := v.rows(pipe)
	if err != nil {
		return rpc.StatusError, nil, err
	}
	return rpc.StatusDone, rows, nil
}

// rows answers `show network instance`, for the running plugin and for a router
// that does not run it. The default instance lists the configured interfaces no
// named instance has. The row of a named instance is what the kernel holds, so a
// member that did not join is in no row. A kernel that does not answer is an
// error, and the kernel is asked only for a named instance the filter admits.
//
// A name or a table no instance has is refused. A name and a table that belong
// to two different instances answer an empty list.
func (v instanceView) rows(pipe []sdk.PipeOperation) ([]showNetworkInstanceRow, error) {
	filter, err := parseShowFilter(pipe)
	if err != nil {
		return nil, err
	}
	instances, err := heldInstances(v.instances.Instances(), v.only)
	if err != nil {
		return nil, err
	}
	filter.only = v.only
	if err := refuseUnknownInstance(instances, filter); err != nil {
		return nil, err
	}
	if err := refuseUnknownTable(instances, filter); err != nil {
		return nil, err
	}
	held, err := v.kernelInstances(filter)
	if err != nil {
		return nil, err
	}
	rows := make([]showNetworkInstanceRow, 0, len(instances))
	for i := range instances {
		if !filter.admits(&instances[i]) {
			continue
		}
		interfaces, state := v.unassigned, stateActive
		if instances[i].Name != ni.DefaultName {
			members, present := held.interfaces(&instances[i])
			if !present {
				state = stateFailed
			}
			interfaces = members
		}
		rows = append(rows, buildNetworkInstanceRow(instances[i], state, interfaces, v.l3vpn))
	}
	return rows, nil
}

func buildNetworkInstanceRow(inst ni.Instance, state string, interfaces []string, l3vpn map[string]ni.InstanceL3VPN) showNetworkInstanceRow {
	row := showNetworkInstanceRow{
		Name:       inst.Name,
		TableID:    inst.TableID,
		State:      state,
		Interfaces: append([]string{}, interfaces...),
	}
	if inst.Name == ni.DefaultName {
		return row
	}
	cfg, ok := l3vpn[inst.Name]
	if !ok {
		return row
	}
	row.RouteDistinguisher = cfg.RouteDistinguisher
	if len(cfg.RouteTargets.Import) > 0 {
		row.RouteTargetImport = slices.Clone(cfg.RouteTargets.Import)
	}
	if len(cfg.RouteTargets.Export) > 0 {
		row.RouteTargetExport = slices.Clone(cfg.RouteTargets.Export)
	}
	if len(cfg.RouteTargets.AllowCE) > 0 {
		row.RouteTargetAllowCE = slices.Clone(cfg.RouteTargets.AllowCE)
	}
	return row
}

// kernelInstances reads the kernel when filter admits a named instance, and
// answers the zero value when it admits none.
func (v instanceView) kernelInstances(filter showFilter) (kernelInstances, error) {
	named := v.instances.Named()
	first := slices.IndexFunc(named, func(instance ni.Instance) bool { return filter.admits(&instance) })
	if first < 0 {
		return kernelInstances{}, nil
	}
	links, err := v.kernel(named[first].Name)
	if err != nil {
		return kernelInstances{}, err
	}
	return newKernelInstances(links, v.devices), nil
}

// showOnVPP answers `show network instance` when interface backend is vpp and
// the plugin is running, keeping showWithoutPlugin ahead of any iface lookup.
func showOnVPP(ctx *plugindispatch.CommandContext, pipe []sdk.PipeOperation) ([]showNetworkInstanceRow, error) {
	const unavailable = cmdShowNetworkInstance + ": the interfaces of the router could not be read"
	lifecycle := ctx.Reactor()
	if lifecycle == nil {
		return rowsOnVPP(nil, nil, nil, pipe, nil, ctx.Instance)
	}
	tree := lifecycle.GetConfigTree()
	if tree == nil {
		return nil, opererr.New(unavailable, "the daemon holds no running config", "ze show doctor")
	}
	running := config.ActiveConfigMap(tree)
	instances, err := ni.ParseMap(running)
	if err != nil {
		return nil, err
	}
	kinds, err := interfaceKinds()
	if err != nil {
		return nil, opererr.Wrap(err, "the interfaces of the network instances could not be read",
			"the compiled interface schema is unavailable", "ze doctor")
	}
	var tb iface.TableInstanceBackend
	if b := iface.GetBackend(); b != nil {
		tb, _ = b.(iface.TableInstanceBackend)
	}
	return rowsOnVPP(instances, running, kinds, pipe, tb, ctx.Instance)
}

// rowsOnVPP answers the rows from the tables VPP holds, for the instance named
// only, or for every instance when only is "".
func rowsOnVPP(instances *ni.Registry, root map[string]any, kinds []string, pipe []sdk.PipeOperation, tb iface.TableInstanceBackend, only string) ([]showNetworkInstanceRow, error) {
	filter, err := parseShowFilter(pipe)
	if err != nil {
		return nil, err
	}
	all, err := heldInstances(instances.Instances(), only)
	if err != nil {
		return nil, err
	}
	filter.only = only
	if err := refuseUnknownInstance(all, filter); err != nil {
		return nil, err
	}
	if err := refuseUnknownTable(all, filter); err != nil {
		return nil, err
	}
	l3vpn, err := ni.ParseL3VPNMap(root)
	if err != nil {
		return nil, err
	}
	unassigned := ni.UnassignedInterfaces(instances, root, kinds)
	var have4, have6 map[uint32]bool
	var byTable map[uint32][]string
	named := instances.Named()
	if first := slices.IndexFunc(named, func(inst ni.Instance) bool { return filter.admits(&inst) }); first >= 0 {
		if tb == nil {
			return nil, opererr.New(
				"the VPP FIB tables of the network instances could not be read",
				"the VPP table backend is unavailable",
				"ze show doctor",
			)
		}
		tables, err := tb.ListInstanceTables()
		if err != nil {
			return nil, opererr.Wrap(err,
				"network instance "+named[first].Name+": the VPP FIB tables could not be read",
				"VPP did not answer the FIB table dump",
				"ze show doctor",
			)
		}
		bindings, err := tb.ListInterfaceTableBindings()
		if err != nil {
			return nil, opererr.Wrap(err,
				"network instance "+named[first].Name+": the VPP interface table bindings could not be read",
				"VPP did not answer sw_interface_get_table",
				"ze show doctor",
			)
		}
		have4 = make(map[uint32]bool, len(tables))
		have6 = make(map[uint32]bool, len(tables))
		for i := range tables {
			if tables[i].IsIP6 {
				have6[tables[i].TableID] = true
			} else {
				have4[tables[i].TableID] = true
			}
		}
		byTable = make(map[uint32][]string)
		for i := range bindings {
			if bindings[i].Table4 != bindings[i].Table6 {
				continue
			}
			byTable[bindings[i].Table4] = append(byTable[bindings[i].Table4], bindings[i].Name)
		}
		for tableID := range byTable {
			slices.Sort(byTable[tableID])
		}
	}
	rows := make([]showNetworkInstanceRow, 0, len(all))
	for i := range all {
		if !filter.admits(&all[i]) {
			continue
		}
		interfaces, state := unassigned, stateActive
		if all[i].Name != ni.DefaultName {
			if !have4[all[i].TableID] || !have6[all[i].TableID] {
				state = stateFailed
			}
			interfaces = byTable[all[i].TableID]
		}
		rows = append(rows, buildNetworkInstanceRow(all[i], state, interfaces, l3vpn))
	}
	return rows, nil
}

// showFilter holds the `| limit` values of one command. byTable says a table
// was given, because table 0 is a value an operator can type. only is the
// instance the command runs in, which no `| limit` value widens.
type showFilter struct {
	only    string
	name    string
	table   uint32
	byTable bool
}

func (f showFilter) admits(instance *ni.Instance) bool {
	if f.only != "" && instance.Name != f.only {
		return false
	}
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
