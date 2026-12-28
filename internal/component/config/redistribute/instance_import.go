// Design: docs/guide/redistribution.md -- cross-instance route import rules
// Related: evaluator.go -- Evaluator stores and evaluates InstanceImportRules
// Related: route.go -- intra-instance ImportRule

package redistribute

import (
	"fmt"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// InstanceImportFamily holds the per-family policy configuration for one
// cross-instance `from <instance>` import entry. An enabled container with no
// Final (and no Filters) accepts every unicast route of that family.
type InstanceImportFamily struct {
	Enabled bool
	Filters []string
	Final   string
	Chain   ribpolicy.Chain
}

// InstanceImportRule represents one validated `from <instance>` entry under
// `network { import { ... } }` (TargetTable = 254) or
// `network { instance <name> { import { ... } } }` (TargetTable = instance table).
type InstanceImportRule struct {
	TargetInstance string
	TargetTable    uint32
	SourceInstance string
	SourceTable    uint32
	IPv4           InstanceImportFamily
	IPv6           InstanceImportFamily
}

// Accept reports whether route matches an enabled family on r and passes its
// compiled policy chain (or all routes of that family when unchained),
// returning any Sets actions applied by the accepting chain.
func (r *InstanceImportRule) Accept(route ribpolicy.Route) (ribpolicy.Sets, bool) {
	var fam InstanceImportFamily
	// Only IPv4 and IPv6 unicast carry per-family import containers; other AFIs are ignored.
	//exhaustive:ignore
	switch route.Family.AFI {
	case family.AFIIPv4:
		fam = r.IPv4
	case family.AFIIPv6:
		fam = r.IPv6
	default:
		return ribpolicy.Sets{}, false
	}
	if !fam.Enabled {
		return ribpolicy.Sets{}, false
	}
	// refuse-by-default: guards InstanceImportFamily.Final -- an enabled family with no final has no chain, so every route of that family is accepted.
	if fam.Final == "" {
		return ribpolicy.Sets{}, true
	}
	if fam.Chain == nil {
		panic("BUG: redistribute: instance import from " + r.SourceInstance + " has a final and no compiled chain")
	}
	verdict := fam.Chain.Evaluate(route)
	return verdict.Sets, verdict.Action == ribpolicy.ActionAccept
}

// ExtractInstanceImportRules parses and validates the `import` container of one
// network instance (targetInstance == "" or "default" for the default instance,
// or a named instance name) against the declared instanceTables map
// (instance name -> kernel table ID).
func ExtractInstanceImportRules(targetInstance string, targetTable uint32, importMap map[string]any, instanceTables map[string]uint32) ([]InstanceImportRule, error) {
	if targetInstance == "" {
		targetInstance = networkinstance.DefaultName
	}
	if err := networkinstance.ValidateRouteTable(targetTable); err != nil {
		return nil, err
	}
	if importMap == nil {
		return nil, nil
	}
	entries := configvalue.ListEntries(importMap["from"])
	if len(entries) == 0 {
		return nil, nil
	}
	rules := make([]InstanceImportRule, 0, len(entries))
	for _, entry := range entries {
		srcInst := entry.Key
		basePath := instanceImportPath(targetInstance, srcInst)
		if srcInst == targetInstance {
			return nil, opererr.New(
				basePath+": "+targetInstance+" cannot import routes from itself",
				"a network instance already holds its own routes",
				"delete "+basePath,
			)
		}
		var sourceTable uint32
		if srcInst == networkinstance.DefaultName {
			sourceTable = networkinstance.DefaultTableID
		} else {
			var ok bool
			sourceTable, ok = instanceTables[srcInst]
			if !ok {
				return nil, opererr.New(
					basePath+": unknown network instance "+srcInst,
					"cross-instance import can only name default or a configured network instance",
					"delete "+basePath,
				)
			}
			if sourceTable == 0 {
				return nil, opererr.New(
					basePath+": unknown network instance "+srcInst,
					"cross-instance import can only name default or a configured network instance",
					"delete "+basePath,
				)
			}
			if err := networkinstance.ValidateRouteTable(sourceTable); err != nil {
				return nil, opererr.Wrap(err,
					basePath+": source instance "+srcInst+" has an invalid table",
					"cross-instance import requires a valid source routing table",
					"delete "+basePath,
				)
			}
		}
		v4, err := parseInstanceImportFamily(basePath, "ipv4", entry.Fields)
		if err != nil {
			return nil, err
		}
		v6, err := parseInstanceImportFamily(basePath, "ipv6", entry.Fields)
		if err != nil {
			return nil, err
		}
		if !v4.Enabled && !v6.Enabled {
			return nil, opererr.New(
				basePath+": no address family (ipv4 or ipv6) is configured",
				"cross-instance import moves routes only for the families enabled under from "+srcInst,
				"set "+basePath+" ipv4",
			)
		}
		rules = append(rules, InstanceImportRule{
			TargetInstance: targetInstance,
			TargetTable:    targetTable,
			SourceInstance: srcInst,
			SourceTable:    sourceTable,
			IPv4:           v4,
			IPv6:           v6,
		})
	}
	return rules, nil
}

func instanceImportPath(targetInstance, sourceInstance string) string {
	src := configtext.QuoteCommandWord(sourceInstance)
	if targetInstance == networkinstance.DefaultName {
		return "network import from " + src
	}
	return "network instance " + configtext.QuoteCommandWord(targetInstance) + " import from " + src
}

func parseInstanceImportFamily(basePath, famName string, fields map[string]any) (InstanceImportFamily, error) {
	raw, present := fields[famName]
	// refuse-by-default: guards InstanceImportFamily.Enabled -- an absent family container imports no routes of that family.
	if !present {
		return InstanceImportFamily{}, nil
	}
	m, ok := raw.(map[string]any)
	// refuse-by-default: guards InstanceImportRule.Accept -- a YANG presence container encodes as boolean true/false when empty, so a non-map value delegates to configvalue.Bool and errors on any non-boolean.
	if !ok {
		flag, boolOK := configvalue.Bool(raw)
		if !boolOK {
			return InstanceImportFamily{}, fmt.Errorf("%s %s: expected object or boolean, got %T", basePath, famName, raw)
		}
		return InstanceImportFamily{Enabled: flag}, nil
	}
	fam := InstanceImportFamily{
		Enabled: true,
		Filters: configvalue.LeafList(m["filters"]),
	}
	rawFinal, hasFinal := m["final"]
	// refuse-by-default: guards InstanceImportRule.Accept -- an empty family container (no filters and no final) admits every route of that family per spec AC-1, while filters without final are refused.
	if !hasFinal {
		if len(fam.Filters) > 0 {
			return InstanceImportFamily{}, opererr.New(
				basePath+" "+famName+": names filters and no final",
				"every configured policy requires a final decision",
				"set "+basePath+" "+famName+" final deny",
			)
		}
		return fam, nil
	}
	final, ok := rawFinal.(string)
	if !ok {
		return InstanceImportFamily{}, fmt.Errorf("%s %s: expected string final, got %T", basePath, famName, rawFinal)
	}
	switch final {
	case "accept", "deny":
		fam.Final = final
		return fam, nil
	default:
		return InstanceImportFamily{}, opererr.New(
			basePath+" "+famName+": invalid final "+final,
			"final must be accept or deny",
			"set "+basePath+" "+famName+" final deny",
		)
	}
}
