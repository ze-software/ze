// Design: docs/architecture/firewall/backend-command-dispatch.md -- kernel firewall show handlers

package firewallnft

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/show"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// keyName is the response payload key carrying a table, chain, set or group name.
const (
	keyName            = "name"
	keyTable           = "table"
	keyTables          = "tables"
	keyFamily          = "family"
	keyChains          = "chains"
	keyTerms           = "terms"
	keySets            = "sets"
	keyValue           = "value"
	keyType            = "type"
	keyElements        = "elements"
	keyDynamic         = "dynamic"
	keyExternal        = "external"
	keyInterval        = "interval"
	keyKernelSet       = "kernel-set"
	keySize            = "size"
	keyTimeout         = "timeout"
	keyCount           = "count"
	keyExpires         = "expires"
	keyAddress         = "address"
	keySource          = "source"
	keyDestination     = "destination"
	pipeOpLimit        = "limit"
	fixShowRulesetPipe = "show firewall ruleset | limit name <name>"
	fixShowGroupPipe   = "show firewall group | limit name <group>"
)

var errDynamicReadNoBackend = errors.New("firewall: no backend configured for live set readback")

// dynamicSetReader is an optional backend capability for reading live
// packet-learned elements of a SetFlagDynamic kernel set.
type dynamicSetReader interface {
	ReadDynamicSetElements(tableName string, family firewall.TableFamily, setName string) ([]firewall.SetElement, error)
}

// liveSetReader is an optional backend capability for reading full live kernel
// set contents (including concatenated pair elements and interval address
// prefixes) for SetFlagExternal and SetFlagDynamic sets.
type liveSetReader interface {
	readLiveSetFromKernel(tableName string, family firewall.TableFamily, setName string) (firewall.Set, error)
}

// showFirewallRulesetCommand is the enricher registry key for this handler's
// output. A plugin that wants to add to it declares an enricher naming this
// exact string (EnricherDecl.Command), so the two spellings are one contract
// and TestShowRulesetEnricherCommandIsStable pins it.
const (
	showFirewallRulesetCommand = "show firewall ruleset"
	showFirewallGroupCommand   = "show firewall group"
)

// rulesetBackend returns the active firewall backend and its registered name.
// Swappable in tests so handler narrowing can be verified without mutating the
// process-wide kernel backend registration.
var rulesetBackend = func() (firewall.Backend, string) {
	return firewall.GetBackend(), firewall.ActiveBackendName()
}

func init() {
	command.RegisterShape([]string{showFirewallRulesetCommand}, command.ShapeTab)
	command.RegisterColumns([]string{showFirewallRulesetCommand},
		command.ColumnOrder{keyTable, keyFamily, keyChains, keySets},
	)
	command.RegisterAddressFields([]string{showFirewallRulesetCommand})
	command.MustRegisterEnvelopeTextRenderer([]string{keyTable, keyFamily, keyChains, keySets}, drawRulesetText)

	command.RegisterShape([]string{showFirewallGroupCommand}, command.ShapeTab)
	command.RegisterColumns([]string{showFirewallGroupCommand},
		command.ColumnOrder{keyName, keyTables, "members"},
	)
	command.RegisterAddressFields([]string{showFirewallGroupCommand})

	command.RegisterPipeFilters([]string{showFirewallRulesetCommand}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow firewall rulesets by table name",
		Argument:    command.ArgText,
		Keys:        []string{keyName},
		KeyKinds:    map[string]string{keyName: command.ValueKindName},
	})
	command.RegisterPipeFilters([]string{showFirewallGroupCommand}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Show the set elements of one firewall group",
		Argument:    command.ArgText,
		Keys:        []string{keyName},
		KeyKinds:    map[string]string{keyName: command.ValueKindName},
	})
	// One word after either command is the table or group name: `show firewall
	// group web-servers` runs as `| limit name web-servers` (the 2026-12-09
	// ruling), `show firewall ruleset wan` as `| limit name wan`.
	command.RegisterDefaultSelector([]string{showFirewallRulesetCommand, showFirewallGroupCommand}, command.SelectByKey(keyName))

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-firewall:show-ruleset",
			Handler:    handleShowFirewallRuleset,
		},
		pluginserver.RPCRegistration{
			WireMethod: "ze-firewall:show-group",
			Handler:    handleShowFirewallGroup,
		},
	)
}

// handleShowFirewallRuleset lists every applied table, or the one table
// `| limit name <table>` names. A word typed after the command reaches it
// already rewritten into that pipe by the dispatcher, which judged the value
// by the name kind.
func handleShowFirewallRuleset(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	wantedNames := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, keyName)
	if len(wantedNames) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show firewall ruleset: multiple limit name filters are not supported",
			"show firewall ruleset narrows to one table name at a time",
			fixShowRulesetPipe,
		)), nil
	}

	b, activeBackend := rulesetBackend()
	if b == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"firewall: no backend configured",
			"firewall section absent from config",
			"configure a firewall block and commit",
		)), nil
	}
	if activeBackend != "" {
		if activeBackend != backendName {
			var buf textbuf.Buffer
			buf.Str("firewall: backend \"").Str(activeBackend).Str("\" does not support ruleset readback")
			return plugin.OperatorErrorResponse(opererr.New(
				buf.String(),
				"only "+backendName+" supports live nftables ruleset readback",
				"show firewall group",
			)), nil
		}
	}

	applied := firewall.LastApplied()
	if len(wantedNames) == 0 {
		type namedTable struct {
			bare  string
			table *firewall.Table
		}
		ordered := make([]namedTable, 0, len(applied))
		for i := range applied {
			ordered = append(ordered, namedTable{
				bare:  firewall.StripZeTablePrefix(applied[i].Name),
				table: &applied[i],
			})
		}
		slices.SortFunc(ordered, func(a, b namedTable) int {
			if a.bare < b.bare {
				return -1
			}
			if a.bare > b.bare {
				return 1
			}
			return 0
		})
		tables := make([]map[string]any, 0, len(ordered))
		for _, entry := range ordered {
			data, err := buildRulesetTable(b, entry.table, entry.bare)
			if err != nil {
				return plugin.OperatorErrorResponse(opererr.Wrap(
					err,
					"firewall: could not read counters for table "+entry.bare,
					"the firewall backend returned an error",
					"ze show doctor",
				)), nil //nolint:nilerr // operational error via Response
			}
			tables = append(tables, data)
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{keyTables: tables},
		}, nil
	}

	wanted := wantedNames[0]
	var target *firewall.Table
	names := make([]string, 0, len(applied))
	for i := range applied {
		bare := firewall.StripZeTablePrefix(applied[i].Name)
		names = append(names, bare)
		if bare == wanted {
			target = &applied[i]
		}
	}
	if target == nil {
		slices.Sort(names)
		var why textbuf.Buffer
		if len(names) == 0 {
			why.Str("no firewall tables have been applied")
		} else {
			why.Str("valid tables: ").Str(textbuf.Join(names, ", "))
		}
		var what textbuf.Buffer
		what.Str("firewall: table \"").Str(wanted).Str("\" not found")
		return plugin.OperatorErrorResponse(opererr.New(
			what.String(),
			why.String(),
			showFirewallRulesetCommand,
		)), nil
	}

	data, err := buildRulesetTable(b, target, wanted)
	if err != nil {
		return plugin.OperatorErrorResponse(opererr.Wrap(
			err,
			"firewall: could not read counters for table "+wanted,
			"the firewall backend returned an error",
			"ze show doctor",
		)), nil //nolint:nilerr // operational error via Response
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map(data),
	}, nil
}

func buildRulesetTable(b firewall.Backend, target *firewall.Table, bareName string) (map[string]any, error) {
	counters, err := b.GetCounters(target.Name)
	if err != nil {
		return nil, err
	}

	byChain := make(map[string]map[string]firewall.TermCounter, len(counters))
	for i := range counters {
		m := make(map[string]firewall.TermCounter, len(counters[i].Terms))
		for _, tc := range counters[i].Terms {
			if tc.Name == "" {
				continue
			}
			m[tc.Name] = tc
		}
		byChain[counters[i].Chain] = m
	}

	chainRows := make([]map[string]any, 0, len(target.Chains))
	for i := range target.Chains {
		ch := &target.Chains[i]
		if firewall.IsDynamicHelperChain(ch.Name) {
			continue
		}
		ctrs := byChain[ch.Name]
		termRows := make([]map[string]any, 0, len(ch.Terms))
		for j := range ch.Terms {
			name := ch.Terms[j].Name
			tc := ctrs[name]
			termRows = append(termRows, map[string]any{
				keyName:   name,
				"packets": tc.Packets,
				"bytes":   tc.Bytes,
			})
		}
		chainRows = append(chainRows, map[string]any{
			keyName:   ch.Name,
			"is-base": ch.IsBase,
			"hook":    ch.Hook.String(),
			"policy":  ch.Policy.String(),
			keyTerms:  termRows,
		})
	}

	// The sets are part of the ruleset an operator asked to read, and until
	// 2026-09 this payload carried none: the chains named a set and the
	// addresses in it were nowhere. They are also what an enricher has to
	// attach to, so a plugin that knows where an address came from has
	// somewhere to put the name.
	setRows := make([]map[string]any, 0, len(target.Sets))
	for i := range target.Sets {
		set := &target.Sets[i]
		if set.Flags&firewall.SetFlagDynamic != 0 {
			liveElems, err := readLiveDynamicSetElements(b, target.Name, target.Family, set.Name)
			if err != nil {
				return nil, err
			}
			elementRows := make([]map[string]any, 0, len(liveElems))
			for j := range liveElems {
				el := &liveElems[j]
				elementRows = append(elementRows, map[string]any{
					keyValue:   el.Value,
					keyExpires: formatRemainingExpires(el.Expires),
				})
			}
			row := map[string]any{
				keyName:     set.Name,
				keyType:     set.Type.String(),
				keyDynamic:  true,
				keySize:     set.Size,
				keyTimeout:  set.Timeout,
				keyCount:    len(liveElems),
				keyElements: elementRows,
			}
			if set.GroupName != "" {
				row["group"] = set.GroupName
			}
			setRows = append(setRows, row)
			continue
		}
		if set.Flags&firewall.SetFlagExternal != 0 {
			liveSet, err := readLiveSet(b, target.Name, target.Family, set)
			if err != nil {
				return nil, err
			}
			elementRows := formatExternalRulesetElements(set, &liveSet)
			row := map[string]any{
				keyName:     set.Name,
				keyType:     set.Type.String(),
				keyExternal: true,
				keyInterval: set.Flags&firewall.SetFlagInterval != 0,
				keyCount:    len(elementRows),
				keyElements: elementRows,
			}
			if set.Size > 0 {
				row[keySize] = set.Size
			}
			if set.Timeout > 0 {
				row[keyTimeout] = set.Timeout
			}
			if set.GroupName != "" {
				row["group"] = set.GroupName
			}
			setRows = append(setRows, row)
			continue
		}
		if isPairSetType(set.Type) {
			elementRows := formatPairElementRows(set.PairElements)
			row := map[string]any{
				keyName:     set.Name,
				keyType:     set.Type.String(),
				keyElements: elementRows,
			}
			if set.GroupName != "" {
				row["group"] = set.GroupName
			}
			setRows = append(setRows, row)
			continue
		}
		elementRows := make([]map[string]any, 0, len(set.Elements))
		for j := range set.Elements {
			element := &set.Elements[j]
			row := map[string]any{keyValue: element.Value}
			if element.IntervalEnd {
				row["interval-end"] = true
			}
			if element.Timeout > 0 {
				row["timeout-seconds"] = element.Timeout
			}
			elementRows = append(elementRows, row)
		}
		setRows = append(setRows, map[string]any{
			keyName: set.Name,
			// The nftables-native token (ipv4_addr, inet_service), never the
			// numeric SetType. An operator reads this payload, and every
			// other typed field beside it renders through String() too.
			keyType:     set.Type.String(),
			keyElements: elementRows,
		})
	}

	data := map[string]any{
		keyTable:  bareName,
		keyFamily: target.Family.String(),
		keyChains: chainRows,
		keySets:   setRows,
	}

	// A registered enricher may now add what only its owner knows: the
	// address-group plugin attaches the source name that supplied each address.
	// An owner with nothing to add returns nothing and the payload is
	// unchanged, so a node running no enricher renders exactly as before.
	show.Enrich(showFirewallRulesetCommand, data)
	return data, nil
}

// handleShowFirewallGroup lists every applied group, or the set elements of
// the one group `| limit name <group>` names. A word typed after the command
// reaches it already rewritten into that pipe by the dispatcher (the 2026-12-09
// default selector), which judged the value by the name kind.
func handleShowFirewallGroup(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	wantedNames := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, keyName)
	if len(wantedNames) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show firewall group: multiple limit name filters are not supported",
			"show firewall group narrows to one group name at a time",
			fixShowGroupPipe,
		)), nil
	}
	applied := firewall.LastApplied()
	type groupEntry struct {
		table       string
		kernelTable string
		family      firewall.TableFamily
		set         *firewall.Set
	}
	groups := make(map[string][]groupEntry)
	bySetName := make(map[string]string)
	names := make([]string, 0)
	for i := range applied {
		tbl := &applied[i]
		bareTable := firewall.StripZeTablePrefix(tbl.Name)
		for j := range tbl.Sets {
			set := &tbl.Sets[j]
			displayName := set.Name
			if set.GroupName != "" {
				displayName = set.GroupName
			}
			if _, seen := groups[displayName]; !seen {
				names = append(names, displayName)
			}
			if set.Name != displayName {
				bySetName[set.Name] = displayName
			}
			groups[displayName] = append(groups[displayName], groupEntry{
				table:       bareTable,
				kernelTable: tbl.Name,
				family:      tbl.Family,
				set:         set,
			})
		}
	}
	slices.Sort(names)

	if len(wantedNames) == 0 {
		var liveBackend firewall.Backend
		loadedBackend := false
		list := make([]map[string]any, 0, len(names))
		for _, n := range names {
			entries := groups[n]
			tables := make([]string, 0, len(entries))
			total := 0
			var dynSet *firewall.Set
			var extSet *firewall.Set
			for _, e := range entries {
				tables = append(tables, e.table)
				if e.set.Flags&firewall.SetFlagDynamic != 0 {
					if !loadedBackend {
						liveBackend, _ = rulesetBackend()
						loadedBackend = true
					}
					liveElems, err := readLiveDynamicSetElements(liveBackend, e.kernelTable, e.family, e.set.Name)
					if err != nil {
						return plugin.OperatorErrorResponse(opererr.Wrap(
							err,
							"firewall: could not read live dynamic group "+n,
							"the firewall backend returned an error while querying kernel set elements",
							"ze show doctor",
						)), nil //nolint:nilerr // operational error via Response
					}
					total += len(liveElems)
					dynSet = e.set
					continue
				}
				if e.set.Flags&firewall.SetFlagExternal != 0 {
					if !loadedBackend {
						liveBackend, _ = rulesetBackend()
						loadedBackend = true
					}
					liveSet, err := readLiveSet(liveBackend, e.kernelTable, e.family, e.set)
					if err != nil {
						return plugin.OperatorErrorResponse(opererr.Wrap(
							err,
							"firewall: could not read live external group "+n,
							"the firewall backend returned an error while querying kernel set elements",
							"ze show doctor",
						)), nil //nolint:nilerr // operational error via Response
					}
					total += liveSetElementCount(&liveSet)
					extSet = e.set
					continue
				}
				total += len(e.set.Elements) + len(e.set.PairElements)
			}
			row := map[string]any{
				keyName:   n,
				keyTables: tables,
				"members": total,
			}
			if dynSet != nil {
				row[keyDynamic] = true
				row[keySize] = dynSet.Size
				row[keyTimeout] = dynSet.Timeout
				row[keyCount] = total
			}
			if extSet != nil {
				row[keyExternal] = true
				row[keyKernelSet] = extSet.Name
				if extSet.Size > 0 {
					row[keySize] = extSet.Size
				}
				if extSet.Timeout > 0 {
					row[keyTimeout] = extSet.Timeout
				}
				row[keyCount] = total
			}
			list = append(list, row)
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data: plugin.Map{
				"groups": list,
			},
		}, nil
	}

	wanted := wantedNames[0]
	entries, ok := groups[wanted]
	if !ok {
		if alias, found := bySetName[wanted]; found {
			wanted = alias
			entries, ok = groups[alias]
		}
	}
	if !ok {
		var what, why textbuf.Buffer
		what.Str("firewall: group \"").Str(wanted).Str("\" not found")
		if len(names) == 0 {
			why.Str("no firewall groups have been applied")
		} else {
			why.Str("valid groups: ").Str(textbuf.Join(names, ", "))
		}
		return plugin.OperatorErrorResponse(opererr.New(
			what.String(),
			why.String(),
			showFirewallGroupCommand,
		)), nil
	}

	if len(entries) == 1 && entries[0].set.Flags&firewall.SetFlagDynamic != 0 {
		e := entries[0]
		liveBackend, _ := rulesetBackend()
		liveElems, err := readLiveDynamicSetElements(liveBackend, e.kernelTable, e.family, e.set.Name)
		if err != nil {
			return plugin.OperatorErrorResponse(opererr.Wrap(
				err,
				"firewall: could not read live dynamic group "+wanted,
				"the firewall backend returned an error while querying kernel set elements",
				"ze show doctor",
			)), nil //nolint:nilerr // operational error via Response
		}
		elementRows := make([]map[string]any, 0, len(liveElems))
		for i := range liveElems {
			el := &liveElems[i]
			elementRows = append(elementRows, map[string]any{
				keyAddress: el.Value,
				keyExpires: formatRemainingExpires(el.Expires),
			})
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data: plugin.Map{
				keyName:     wanted,
				keyTable:    e.table,
				keyType:     e.set.Type.String(),
				keyDynamic:  true,
				keySize:     e.set.Size,
				keyTimeout:  e.set.Timeout,
				keyCount:    len(liveElems),
				keyElements: elementRows,
			},
		}, nil
	}

	if len(entries) == 1 && entries[0].set.Flags&firewall.SetFlagExternal != 0 {
		e := entries[0]
		liveBackend, _ := rulesetBackend()
		liveSet, err := readLiveSet(liveBackend, e.kernelTable, e.family, e.set)
		if err != nil {
			return plugin.OperatorErrorResponse(opererr.Wrap(
				err,
				"firewall: could not read live external group "+wanted,
				"the firewall backend returned an error while querying kernel set elements",
				"ze show doctor",
			)), nil //nolint:nilerr // operational error via Response
		}
		elementRows := formatExternalGroupElements(e.set, &liveSet)
		data := plugin.Map{
			keyName:      wanted,
			keyTable:     e.table,
			keyKernelSet: e.set.Name,
			keyType:      e.set.Type.String(),
			keyExternal:  true,
			keyInterval:  e.set.Flags&firewall.SetFlagInterval != 0,
			keyCount:     len(elementRows),
			keyElements:  elementRows,
		}
		if e.set.Size > 0 {
			data[keySize] = e.set.Size
		}
		if e.set.Timeout > 0 {
			data[keyTimeout] = e.set.Timeout
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   data,
		}, nil
	}

	perTable := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if e.set.Flags&firewall.SetFlagDynamic != 0 {
			liveBackend, _ := rulesetBackend()
			liveElems, err := readLiveDynamicSetElements(liveBackend, e.kernelTable, e.family, e.set.Name)
			if err != nil {
				return plugin.OperatorErrorResponse(opererr.Wrap(
					err,
					"firewall: could not read live dynamic group "+wanted,
					"the firewall backend returned an error while querying kernel set elements",
					"ze show doctor",
				)), nil //nolint:nilerr // operational error via Response
			}
			elementRows := make([]map[string]any, 0, len(liveElems))
			for i := range liveElems {
				el := &liveElems[i]
				elementRows = append(elementRows, map[string]any{
					keyAddress: el.Value,
					keyExpires: formatRemainingExpires(el.Expires),
				})
			}
			perTable = append(perTable, map[string]any{
				keyTable:    e.table,
				keyType:     e.set.Type.String(),
				keyDynamic:  true,
				keySize:     e.set.Size,
				keyTimeout:  e.set.Timeout,
				keyCount:    len(liveElems),
				keyElements: elementRows,
			})
			continue
		}
		if e.set.Flags&firewall.SetFlagExternal != 0 {
			liveBackend, _ := rulesetBackend()
			liveSet, err := readLiveSet(liveBackend, e.kernelTable, e.family, e.set)
			if err != nil {
				return plugin.OperatorErrorResponse(opererr.Wrap(
					err,
					"firewall: could not read live external group "+wanted,
					"the firewall backend returned an error while querying kernel set elements",
					"ze show doctor",
				)), nil //nolint:nilerr // operational error via Response
			}
			elementRows := formatExternalGroupElements(e.set, &liveSet)
			row := map[string]any{
				keyTable:     e.table,
				keyKernelSet: e.set.Name,
				keyType:      e.set.Type.String(),
				keyExternal:  true,
				keyInterval:  e.set.Flags&firewall.SetFlagInterval != 0,
				keyCount:     len(elementRows),
				keyElements:  elementRows,
			}
			if e.set.Size > 0 {
				row[keySize] = e.set.Size
			}
			if e.set.Timeout > 0 {
				row[keyTimeout] = e.set.Timeout
			}
			perTable = append(perTable, row)
			continue
		}
		if isPairSetType(e.set.Type) {
			perTable = append(perTable, map[string]any{
				keyTable:     e.table,
				keyKernelSet: e.set.Name,
				keyType:      e.set.Type.String(),
				keyElements:  formatPairElementRows(e.set.PairElements),
			})
			continue
		}
		elems := make([]string, 0, len(e.set.Elements))
		for _, el := range e.set.Elements {
			elems = append(elems, el.Value)
		}
		perTable = append(perTable, map[string]any{
			keyTable:    e.table,
			keyType:     int(e.set.Type),
			keyElements: elems,
		})
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			keyName:   wanted,
			keyTables: perTable,
		},
	}, nil
}

// readLiveDynamicSetElements queries live kernel set elements for one
// SetFlagDynamic set. Prefers the targeted dynamicSetReader interface and
// falls back to ListTables on generic Backend implementations.
func readLiveDynamicSetElements(b firewall.Backend, tableName string, family firewall.TableFamily, setName string) ([]firewall.SetElement, error) {
	if b == nil {
		return nil, errDynamicReadNoBackend
	}
	if reader, ok := b.(dynamicSetReader); ok {
		return reader.ReadDynamicSetElements(tableName, family, setName)
	}
	tables, err := b.ListTables()
	if err != nil {
		return nil, err
	}
	for i := range tables {
		if tables[i].Name != tableName {
			continue
		}
		for j := range tables[i].Sets {
			if tables[i].Sets[j].Name != setName {
				continue
			}
			out := slices.Clone(tables[i].Sets[j].Elements)
			slices.SortFunc(out, func(a, b firewall.SetElement) int {
				return strings.Compare(a.Value, b.Value)
			})
			return out, nil
		}
	}
	var tb textbuf.Buffer
	return nil, errors.New(tb.Str("firewall: live dynamic set \"").Str(setName).Str("\" not found in table \"").Str(tableName).Byte('"').String())
}

// readLiveSet queries the live kernel set (unary or concatenated pair) for a
// SetFlagExternal or SetFlagDynamic set. Prefers liveSetReader, then falls back
// to dynamicSetReader (unary only), then Backend.ListTables.
func readLiveSet(b firewall.Backend, tableName string, family firewall.TableFamily, set *firewall.Set) (firewall.Set, error) {
	if b == nil {
		return firewall.Set{}, errDynamicReadNoBackend
	}
	if reader, ok := b.(liveSetReader); ok {
		return reader.readLiveSetFromKernel(tableName, family, set.Name)
	}
	if !isPairSetType(set.Type) {
		if reader, ok := b.(dynamicSetReader); ok {
			elems, err := reader.ReadDynamicSetElements(tableName, family, set.Name)
			if err != nil {
				return firewall.Set{}, err
			}
			return firewall.Set{
				Name:     set.Name,
				Type:     set.Type,
				Flags:    set.Flags,
				Size:     set.Size,
				Timeout:  set.Timeout,
				Elements: elems,
			}, nil
		}
	}
	tables, err := b.ListTables()
	if err != nil {
		return firewall.Set{}, err
	}
	for i := range tables {
		if tables[i].Name != tableName {
			continue
		}
		for j := range tables[i].Sets {
			if tables[i].Sets[j].Name != set.Name {
				continue
			}
			found := tables[i].Sets[j]
			found.Elements = slices.Clone(found.Elements)
			found.PairElements = slices.Clone(found.PairElements)
			if len(found.Elements) > 1 {
				slices.SortFunc(found.Elements, func(a, b firewall.SetElement) int {
					return strings.Compare(a.Value, b.Value)
				})
			}
			return found, nil
		}
	}
	var tb textbuf.Buffer
	return firewall.Set{}, errors.New(tb.Str("firewall: live set \"").Str(set.Name).Str("\" not found in table \"").Str(tableName).Byte('"').String())
}

func isPairSetType(st firewall.SetType) bool {
	return st == firewall.SetTypeIPv4Pair || st == firewall.SetTypeIPv6Pair
}

func liveSetElementCount(s *firewall.Set) int {
	if isPairSetType(s.Type) {
		return len(s.PairElements)
	}
	return len(s.Elements)
}

func formatPairElementRows(pairs []firewall.SetElementPair) []map[string]any {
	rows := make([]map[string]any, 0, len(pairs))
	for _, p := range pairs {
		rows = append(rows, map[string]any{
			keySource:      p.Src.String(),
			keyDestination: p.Dst.String(),
		})
	}
	return rows
}

func formatExternalGroupElements(desired, live *firewall.Set) []map[string]any {
	if isPairSetType(desired.Type) {
		return formatPairElementRows(live.PairElements)
	}
	rows := make([]map[string]any, 0, len(live.Elements))
	hasTimeout := desired.Flags&firewall.SetFlagTimeout != 0
	for i := range live.Elements {
		el := &live.Elements[i]
		row := map[string]any{keyAddress: el.Value}
		if hasTimeout && el.Expires > 0 {
			row[keyExpires] = formatRemainingExpires(el.Expires)
		}
		rows = append(rows, row)
	}
	return rows
}

func formatExternalRulesetElements(desired, live *firewall.Set) []map[string]any {
	if isPairSetType(desired.Type) {
		return formatPairElementRows(live.PairElements)
	}
	rows := make([]map[string]any, 0, len(live.Elements))
	hasTimeout := desired.Flags&firewall.SetFlagTimeout != 0
	for i := range live.Elements {
		el := &live.Elements[i]
		row := map[string]any{keyValue: el.Value}
		if hasTimeout && el.Expires > 0 {
			row[keyExpires] = formatRemainingExpires(el.Expires)
		}
		rows = append(rows, row)
	}
	return rows
}

// formatRemainingExpires renders a kernel element's remaining lifetime using
// whole seconds (or milliseconds below one second) without fmt.Sprintf.
func formatRemainingExpires(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	var tb textbuf.Buffer
	if d < time.Second {
		return tb.Int(d.Milliseconds()).Str("ms").String()
	}
	return tb.Int(int64(d / time.Second)).Byte('s').String()
}
