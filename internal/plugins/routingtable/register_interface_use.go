// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface

package routingtable

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	rt "github.com/ze-software/ze/internal/core/routingtable"
)

// A routing rule sees the device of an instance and never its member, so a rule
// that names a member would match nothing. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a routing rule",
		SchemaPaths: []string{"routing/rule/input-interface"},
		Kind:        ni.InterfaceUseName,
		Values:      ruleInputInterfaces,
	}); err != nil {
		panic("BUG: routing-table: interface use: " + err.Error())
	}
}

// ruleInputInterfaces answers the input interface of every routing rule that has
// one. No leaf disables a rule, so each one counts.
func ruleInputInterfaces(root map[string]any) []ni.InterfaceUseValue {
	section, _ := root[rt.ConfigRoot].(map[string]any) // no routing block has no rule
	var values []ni.InterfaceUseValue
	for _, rule := range configvalue.ListEntries(section[rt.RuleListKey]) {
		name, _ := rule.Fields["input-interface"].(string) // a rule without the leaf names no interface
		if name == "" {
			continue
		}
		values = append(values, ni.InterfaceUseValue{
			Value: name,
			Path:  "routing rule " + configtext.QuoteCommandWord(rule.Key) + " input-interface",
		})
	}
	return values
}
