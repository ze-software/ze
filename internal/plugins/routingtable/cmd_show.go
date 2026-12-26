// Design: docs/architecture/api/commands.md -- show routing rule command surface
// Related: yang/ze-routing-table-cmd.yang -- YANG command tree for show routing rule
// Related: register.go -- plugin registration sharing commandDecls and pipeDecls

package routingtable

import (
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	rt "github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	cmdShowRoutingRule  = "show routing rule"
	wireShowRoutingRule = "ze-routingtable:show-routing-rule"

	pipeOpLimit = "limit"
	pipeArgText = "text"

	limitKeyName   = "name"
	limitKeyFamily = "family"
	limitKeyTable  = "table"

	colName           = "name"
	colPriority       = "priority"
	colFamily         = "family"
	colMark           = "mark"
	colMarkMask       = "mark-mask"
	colInputInterface = "input-interface"
	colTable          = "table"
	colTableID        = "table-id"

	valueKindRoutingRuleFamily = "routing-rule-family"

	fixShowRoutingRuleLimit = cmdShowRoutingRule + " | limit name <name>"

	// cmdShowRunningConfig and cmdShowRoutingTables are the fixes of a refused
	// table name. `| get` refuses a field the answer does not hold, so a
	// configuration with no routing table is shown whole.
	cmdShowRunningConfig = "show config running"
	cmdShowRoutingTables = cmdShowRunningConfig + " | get " + rt.ConfigRoot

	// heldNamesListed bounds the names a refusal lists.
	heldNamesListed = 16
)

// showRoutingRuleRow is one operational row returned by `show routing rule`.
// Every JSON key is lowercase kebab-case per docs/architecture/api/commands.md.
type showRoutingRuleRow struct {
	Name           string `json:"name"`
	Priority       uint32 `json:"priority"`
	Family         string `json:"family"`
	Mark           string `json:"mark"`
	MarkMask       string `json:"mark-mask"`
	InputInterface string `json:"input-interface"`
	Table          string `json:"table"`
	TableID        uint32 `json:"table-id"`
}

type routingRuleShowFilter struct {
	name   string
	family RuleFamily
	table  string
}

func checkRoutingRuleFamily(value string) (string, command.ValueVerdict, string) {
	lowered := strings.ToLower(value)
	if _, valid := parseRuleFamily(lowered); !valid {
		return "", command.ValueUnknown, ""
	}
	return lowered, command.ValueAccepted, ""
}

func routingRuleFamilyTokens() []string {
	return []string{familyNameIPv4, familyNameIPv6}
}

func forwardShowRoutingRule(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"routing-table: dispatcher unavailable",
			"command context holds no dispatcher",
			"ze show doctor",
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowRoutingRule, nil, ctx.PeerSelector())
}

// commandDecls declares the commands this plugin serves. Shared by
// registry.Registration and sdk.Registration so both declarations stay equal.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:  cmdShowRoutingRule,
			Shape: rpc.AnswerTypeTable,
			Columns: []string{
				colName, colPriority, colFamily, colMark,
				colMarkMask, colInputInterface, colTable, colTableID,
			},
			DefaultSelector: limitKeyName,
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowRoutingRule, Summary: "Show all active standalone routing rules"},
				{Command: cmdShowRoutingRule + " | limit name tproxy-v4", Summary: "Show a single routing rule by name"},
				{Command: cmdShowRoutingRule + " | limit family ipv4", Summary: "Show IPv4 routing rules only"},
				{Command: cmdShowRoutingRule + " | limit table tproxy", Summary: "Show routing rules targeting table tproxy"},
			},
		},
	}
}

// pipeDecls declares the pipe operations owned by `show routing rule`.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{
			Command:     cmdShowRoutingRule,
			Name:        pipeOpLimit,
			Description: "Narrow routing rules by name, family, or target routing table",
			Argument:    pipeArgText,
			Keys:        []string{limitKeyName, limitKeyFamily, limitKeyTable},
			KeyValues: []rpc.KeyValueDecl{
				{Key: limitKeyName, Kind: command.ValueKindName},
				{Key: limitKeyFamily, Kind: valueKindRoutingRuleFamily},
				{Key: limitKeyTable, Kind: command.ValueKindName},
			},
		},
	}
}

// handleCommand answers `show routing rule` from the active rules. A rule name
// or a table name the plugin does not hold is refused. A filter that names what
// the plugin holds and matches no rule answers an empty list.
func handleCommand(state *routingTableState, cmdName string, pipe []sdk.PipeOperation) (string, any, error) {
	if cmdName != cmdShowRoutingRule {
		var problem textbuf.Buffer
		problem.Str("routing-table: unknown command ").Quoted(cmdName)
		return rpc.StatusError, nil, opererr.New(
			problem.String(),
			"routing-table does not implement that command",
			cmdShowRoutingRule,
		)
	}
	filter, err := parseRoutingRuleShowPipe(pipe)
	if err != nil {
		return rpc.StatusError, nil, err
	}
	rules := state.reconciler.activeRules()
	if refusal := refuseUnknownRule(rules, filter.name); refusal != nil {
		return rpc.StatusError, nil, refusal
	}
	if refusal := refuseUnknownTable(rules, state.snapshotTables(), filter.table); refusal != nil {
		return rpc.StatusError, nil, refusal
	}
	return rpc.StatusDone, formatRoutingRuleRows(rules, filter), nil
}

// refuseUnknownRule refuses a `| limit name` value no active rule carries,
// listing the names the rules carry, so a mistyped name is never answered with
// an empty list. It answers nil for a held name and when no name is given.
func refuseUnknownRule(rules []routingRule, name string) error {
	if name == "" {
		return nil
	}
	held := make([]string, 0, len(rules))
	for i := range rules {
		if rules[i].Name == name {
			return nil
		}
		held = append(held, rules[i].Name)
	}
	var problem, why textbuf.Buffer
	problem.Str(cmdShowRoutingRule).Str(": no routing rule is named ").Quoted(name)
	if len(held) == 0 {
		why.Str("no routing rule is active")
	} else {
		why.Str("the active routing rules are ")
		writeHeldNames(&why, held)
	}
	return opererr.New(problem.String(), why.String(), cmdShowRoutingRule)
}

// refuseUnknownTable refuses a `| limit table` value that is no configured
// routing table, listing the configured ones. A configured table no rule
// selects is held, so it answers nil and the list is empty. The rules are read
// too because a commit installs them before it publishes their tables.
func refuseUnknownTable(rules []routingRule, tables map[string]uint32, name string) error {
	if name == "" {
		return nil
	}
	if _, held := tables[name]; held {
		return nil
	}
	for i := range rules {
		if rules[i].Table == name {
			return nil
		}
	}
	var problem, why textbuf.Buffer
	problem.Str(cmdShowRoutingRule).Str(": no routing table is named ").Quoted(name)
	if len(tables) == 0 {
		why.Str("no routing table is configured")
		return opererr.New(problem.String(), why.String(), cmdShowRunningConfig)
	}
	why.Str("the configured routing tables are ")
	writeHeldNames(&why, slices.Collect(maps.Keys(tables)))
	return opererr.New(problem.String(), why.String(), cmdShowRoutingTables)
}

// writeHeldNames writes names sorted, at most heldNamesListed of them, then
// the count of the rest.
func writeHeldNames(why *textbuf.Buffer, names []string) {
	slices.Sort(names)
	why.Join(names[:min(len(names), heldNamesListed)], ", ")
	if len(names) > heldNamesListed {
		why.Str(" and ").Int(int64(len(names) - heldNamesListed)).Str(" more")
	}
}

func parseRoutingRuleShowPipe(pipe []sdk.PipeOperation) (routingRuleShowFilter, error) {
	var filter routingRuleShowFilter
	for _, op := range pipe {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			return routingRuleShowFilter{}, opererr.New(
				cmdShowRoutingRule+": unsupported pipe operation "+op.Name,
				"supported "+cmdShowRoutingRule+" pipe operations: limit (name, family, table)",
				fixShowRoutingRuleLimit,
			)
		}
		if len(op.Args) != 2 {
			return routingRuleShowFilter{}, opererr.New(
				cmdShowRoutingRule+": limit requires key and value",
				"provide a limit key (name, family, or table) followed by its value",
				fixShowRoutingRuleLimit,
			)
		}
		key := strings.ToLower(op.Args[0])
		val := op.Args[1]
		if val == "" {
			return routingRuleShowFilter{}, opererr.New(
				cmdShowRoutingRule+": empty limit value for key "+key,
				"every | limit filter requires a non-empty value",
				fixShowRoutingRuleLimit,
			)
		}
		switch key {
		case limitKeyName:
			if filter.name != "" {
				return routingRuleShowFilter{}, opererr.New(
					cmdShowRoutingRule+": multiple limit name filters are not supported",
					"specify at most one | limit name filter",
					fixShowRoutingRuleLimit,
				)
			}
			filter.name = val
		case limitKeyFamily:
			if filter.family != RuleFamilyUnspecified {
				return routingRuleShowFilter{}, opererr.New(
					cmdShowRoutingRule+": multiple limit family filters are not supported",
					"specify at most one | limit family filter",
					cmdShowRoutingRule+" | limit family ipv4",
				)
			}
			family, valid := parseRuleFamily(strings.ToLower(val))
			if !valid {
				return routingRuleShowFilter{}, opererr.New(
					cmdShowRoutingRule+": invalid family "+val,
					"valid routing rule families are ipv4 and ipv6",
					cmdShowRoutingRule+" | limit family ipv4",
				)
			}
			filter.family = family
		case limitKeyTable:
			if filter.table != "" {
				return routingRuleShowFilter{}, opererr.New(
					cmdShowRoutingRule+": multiple limit table filters are not supported",
					"specify at most one | limit table filter",
					cmdShowRoutingRule+" | limit table <table-name>",
				)
			}
			filter.table = val
		default:
			return routingRuleShowFilter{}, opererr.New(
				cmdShowRoutingRule+": unknown limit key "+key,
				"valid limit keys for "+cmdShowRoutingRule+": name, family, table",
				fixShowRoutingRuleLimit,
			)
		}
	}
	return filter, nil
}

func formatRoutingRuleRows(rules []routingRule, filter routingRuleShowFilter) []showRoutingRuleRow {
	rows := make([]showRoutingRuleRow, 0, len(rules))
	for i := range rules {
		r := &rules[i]
		if filter.name != "" && r.Name != filter.name {
			continue
		}
		if filter.family != RuleFamilyUnspecified && r.Family != filter.family {
			continue
		}
		if filter.table != "" && r.Table != filter.table {
			continue
		}
		rows = append(rows, showRoutingRuleRow{
			Name:           r.Name,
			Priority:       r.Priority,
			Family:         r.Family.String(),
			Mark:           formatHexUint32(r.Mark),
			MarkMask:       formatHexUint32(r.MarkMask),
			InputInterface: r.InputInterface,
			Table:          r.Table,
			TableID:        r.TableID,
		})
	}
	return rows
}
