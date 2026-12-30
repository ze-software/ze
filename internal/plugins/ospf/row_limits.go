// Design: docs/architecture/cli/output-and-pipes.md
// Related: cmd_pipes.go -- the shared registry and SDK pipe declarations.
// Related: debug_wiring.go -- OSPFv3 instance selection and row tagging.

package ospf

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// Each command takes one limit declaration, including the address-family
// key on OSPFv3. The parser uses the same list to reject misplaced keys.
func rowLimitDecl(cmd string) rpc.PipeDecl {
	decl := rpc.PipeDecl{Command: cmd, Name: ospfPipeLimit, Argument: ospfPipeArgText}
	if cmd == cmdShowNeighbor || cmd == cmdShowIPv6Neighbor {
		decl.Description = "Narrow neighbors by router ID or interface"
		decl.KeyValues = append(decl.KeyValues,
			rpc.KeyValueDecl{Key: colRouterID, Kind: valueKindRouterID},
			rpc.KeyValueDecl{Key: labelInterface, Kind: command.ValueKindName})
	} else {
		decl.Description = "Narrow interfaces by name"
		decl.KeyValues = append(decl.KeyValues, rpc.KeyValueDecl{Key: ospfLimitKeyName, Kind: command.ValueKindName})
	}
	if cmd == cmdShowIPv6Neighbor || cmd == cmdShowIPv6Interface {
		decl.Description += " or address family"
		decl.KeyValues = append(addressFamilyLimitDecl(cmd).KeyValues, decl.KeyValues...)
	}
	for _, kv := range decl.KeyValues {
		decl.Keys = append(decl.Keys, kv.Key)
	}
	return decl
}

type ospfRowLimits struct {
	selection     neighbor.Selection
	addressFamily string
}

func parseOSPFRowLimits(cmd string, pipes []sdk.PipeOperation) (ospfRowLimits, error) {
	var limits ospfRowLimits
	decl := rowLimitDecl(cmd)
	seen := make(map[string]string, len(decl.Keys))
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, ospfPipeLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return ospfRowLimits{}, opererr.New(cmd+" | limit requires a key and a value", decl.Description, cmd)
		}
		key, value := strings.ToLower(op.Args[0]), op.Args[1]
		if !slices.Contains(decl.Keys, key) {
			return ospfRowLimits{}, opererr.New("Unknown limit key "+strconv.Quote(key)+" for "+cmd,
				"Available keys are "+strings.Join(decl.Keys, ", "), cmd)
		}
		if first, duplicate := seen[key]; duplicate {
			return ospfRowLimits{}, opererr.New(cmd+" received | limit "+key+" more than once",
				"Select one "+key+" at a time", cmd+" | limit "+key+" "+configtext.QuoteCommandWord(first))
		}
		seen[key] = value
		switch key {
		case keywordAddressFamily:
			if value == "" {
				return ospfRowLimits{}, unknownAFError(value)
			}
			limits.addressFamily = strings.ToLower(value)
		case colRouterID:
			id, err := types.ParseRouterID(value)
			if err != nil {
				return ospfRowLimits{}, unjudgedLimitValue(cmd, key, value, valueKindRouterID)
			}
			limits.selection.RouterID = &id
		case labelInterface, ospfLimitKeyName:
			if value == "" {
				return ospfRowLimits{}, unjudgedLimitValue(cmd, key, value, command.ValueKindName)
			}
			limits.selection.Interface = value
		}
	}
	return limits, nil
}

// ospfRowView selects the engines first so a name is known if any selected
// engine holds it. Only OSPFv3 adds the instance identity to each row.
func ospfRowView(set *v6EngineSet, v4 *engine, cmd string, pipes []sdk.PipeOperation) (any, error) {
	limits, err := parseOSPFRowLimits(cmd, pipes)
	if err != nil {
		return nil, err
	}
	v3 := cmd == cmdShowIPv6Neighbor || cmd == cmdShowIPv6Interface
	instances := []afInstance{{eng: v4}}
	if v3 {
		instances, err = selectV6InstancesForFilter(set, cmd, limits.addressFamily)
		if err != nil {
			return nil, err
		}
	}
	name := limits.selection.Interface
	if name != "" {
		if err := checkOSPFInterfaceName(instances, cmd, name); err != nil {
			return nil, err
		}
	}
	neighbors := cmd == cmdShowNeighbor || cmd == cmdShowIPv6Neighbor
	detail := ospfPipeDetailRequested(pipes)
	snapshot := func(e *engine) []any {
		switch {
		case neighbors && detail:
			return e.wrapNeighborDetail(v3, limits.selection)
		case neighbors:
			return e.neighborRows(limits.selection)
		case detail:
			return e.interfaceDetailRows(v3, name)
		case v3:
			return e.ipsecInterfaceSnapshot(name)
		default:
			return e.interfaceRows(name)
		}
	}
	var rows []any
	if v3 {
		rows = taggedRows(instances, snapshot)
	} else {
		rows = nonNilAnySlice(snapshot(v4))
	}
	if neighbors {
		return ospfNeighborsEnvelope{Neighbors: rows}, nil
	}
	return ospfInterfacesEnvelope{Interfaces: rows}, nil
}

// A configured interface can have no runtime state yet. It is still a valid
// selection for both the interface and neighbor views.
func checkOSPFInterfaceName(instances []afInstance, cmd, name string) error {
	var names []string
	for _, inst := range instances {
		e := inst.eng
		e.mu.Lock()
		for i := range e.cfg.Interfaces {
			names = append(names, e.cfg.Interfaces[i].Name)
		}
		for key := range e.interfaces {
			names = append(names, key)
		}
		e.mu.Unlock()
	}
	if slices.Contains(names, name) {
		return nil
	}
	why := "No interfaces are configured or active in the selected OSPF instances"
	fix := cmd
	if len(names) != 0 {
		slices.Sort(names)
		names = slices.Compact(names)
		const shownMax = 16
		shown := names[:min(len(names), shownMax)]
		var list textbuf.Buffer
		list.Str("Available OSPF interfaces are ").Str(textbuf.Join(shown, ", "))
		if rest := len(names) - len(shown); rest > 0 {
			list.Str(", and ").Int(int64(rest)).Str(" more")
		}
		why = list.String()
		if cmd == cmdShowNeighbor || cmd == cmdShowIPv6Neighbor {
			fix += " | limit interface "
		} else {
			fix += " | limit name "
		}
		fix += configtext.QuoteCommandWord(names[0])
	}
	return opererr.New("Unknown OSPF interface "+strconv.Quote(name), why, fix)
}
