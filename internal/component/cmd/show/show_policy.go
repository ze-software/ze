// Design: docs/architecture/api/commands.md -- show policy list handler (cross-plugin)

package show

import (
	"slices"
	"sort"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configorder"
)

const (
	policyRootKey         = "policy"
	policyStatementKey    = "statement"
	policyRouteKey        = "route"
	policyRuleKey         = "rule"
	policyEntryKey        = "entry"
	policyNameKey         = "name"
	policyDefaultKey      = "default"
	policyDefaultContinue = "continue"
)

type policyFilterTypeEntry struct {
	Type   string `json:"type"`
	Plugin string `json:"plugin"`
}

type policyStatementSummary struct {
	Name    string `json:"name"`
	Rules   int    `json:"rules"`
	Default string `json:"default"`
}

type policyListSummary struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Entries int    `json:"entries,omitempty"`
}

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-cmd:show-policy-list",
			Handler:    handleShowPolicyList,
		},
	)
	// One document holding three lists of different rows (filter types,
	// statements, match lists) beside their count, so no one column order
	// fits it.
	command.RegisterShape([]string{"show policy list"}, command.ShapeDoc)
}

func handleShowPolicyList(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	typesMap := registry.FilterTypesMap()

	entries := make([]policyFilterTypeEntry, 0, len(typesMap)+1)
	hasStatement := false
	for filterType, pluginName := range typesMap {
		if filterType == policyStatementKey {
			hasStatement = true
		}
		entries = append(entries, policyFilterTypeEntry{
			Type:   filterType,
			Plugin: pluginName,
		})
	}
	if !hasStatement {
		entries = append(entries, policyFilterTypeEntry{
			Type:   policyStatementKey,
			Plugin: policyRootKey,
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Type < entries[j].Type })

	data := plugin.Map{
		"filter-types": entries,
		keyCount:       len(entries),
	}

	if ctx != nil && ctx.Reactor() != nil {
		statements, lists := collectPolicyInstances(ctx.Reactor().GetConfigTree())
		if len(statements) > 0 {
			data["statements"] = statements
		}
		if len(lists) > 0 {
			data["lists"] = lists
		}
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   data,
	}, nil
}

// collectPolicyInstances extracts configured statements and match lists from
// the live config tree without naming plugin-specific list types.
func collectPolicyInstances(cfgTree map[string]any) ([]policyStatementSummary, []policyListSummary) {
	if len(cfgTree) == 0 {
		return nil, nil
	}
	policyMap, ok := cfgTree[policyRootKey].(map[string]any)
	if !ok {
		return nil, nil
	}
	if len(policyMap) == 0 {
		return nil, nil
	}

	var statements []policyStatementSummary
	if stmtEntries, err := configorder.Entries(policyMap, policyStatementKey, policyNameKey); err == nil {
		statements = make([]policyStatementSummary, 0, len(stmtEntries))
		for _, entry := range stmtEntries {
			ruleCount := 0
			if rules, ruleErr := configorder.Entries(entry.Map, policyRuleKey, policyNameKey); ruleErr == nil {
				ruleCount = len(rules)
			}
			defAction := policyDefaultContinue
			if rawDef, ok := entry.Map[policyDefaultKey].(string); ok && rawDef != "" {
				defAction = rawDef
			}
			statements = append(statements, policyStatementSummary{
				Name:    entry.Key,
				Rules:   ruleCount,
				Default: defAction,
			})
		}
	}

	var lists []policyListSummary
	keys := make([]string, 0, len(policyMap))
	for key := range policyMap {
		if strings.HasPrefix(key, "@") {
			continue
		}
		if key == policyStatementKey {
			continue
		}
		if key == policyRouteKey {
			continue
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, listType := range keys {
		listEntries, err := configorder.Entries(policyMap, listType, policyNameKey)
		if err != nil {
			continue
		}
		for _, inst := range listEntries {
			entryCount := countPolicyListEntries(inst.Map)
			lists = append(lists, policyListSummary{
				Type:    listType,
				Name:    inst.Key,
				Entries: entryCount,
			})
		}
	}

	return statements, lists
}

func countPolicyListEntries(inst map[string]any) int {
	if inst == nil {
		return 0
	}
	if rawEntries, ok := inst[policyEntryKey]; ok {
		switch typed := rawEntries.(type) {
		case map[string]any:
			return len(typed)
		case []any:
			return len(typed)
		}
	}
	return 0
}
