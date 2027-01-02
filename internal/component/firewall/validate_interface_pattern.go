// Design: docs/architecture/firewall/README.md -- a pattern over an interface that has a selector
// Related: engine.go -- validateConfiguredFirewallTables, which calls refuseSelectedPatterns
// Related: binding.go -- the devices of names, which a pattern does not get

package firewall

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// refuseSelectedPatterns refuses a rule on a pattern such as "up*" that fits the name of an
// interface with a mac match or an os-name. The kernel compares a pattern with its own names,
// so the rule would match nothing of that interface. A pattern for the sessions that Ze names,
// such as "ppp*", fits no such interface and passes.
func refuseSelectedPatterns(cfg *firewallConfig) error {
	if cfg.RawData == "" {
		return nil
	}
	selected, err := selectedInterfaces(cfg.InterfaceSection)
	if err != nil {
		return err
	}
	if len(selected) == 0 {
		return nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(cfg.RawData), &root); err != nil {
		return fmt.Errorf("firewall config: %w", err)
	}
	for _, term := range configuredTerms(root) {
		when, _ := term.fields["when"].(map[string]any) // a term with no when block names no interface
		for _, leaf := range []string{"input-interface", "output-interface"} {
			pattern, _ := when[leaf].(string) // nor does one without the leaf
			prefix, isPattern := strings.CutSuffix(pattern, "*")
			if !isPattern {
				continue
			}
			if prefix == "" {
				continue // It fits every name that the kernel has.
			}
			fits := slices.DeleteFunc(slices.Clone(selected), func(name string) bool { return !strings.HasPrefix(name, prefix) })
			if len(fits) > 0 {
				return refuseSelectedPattern(term.path+" when "+leaf, pattern, prefix, fits)
			}
		}
	}
	return nil
}

// selectedInterfaces answers, in order, each interface whose device can have another name,
// with the VLAN units of such an entry.
func selectedInterfaces(ifaceSec map[string]any) ([]string, error) {
	if len(ifaceSec) == 0 {
		return nil, nil
	}
	kinds, err := interfaceKindsFromSchema()
	if err != nil {
		return nil, err
	}
	devices := ni.InterfaceDevices(ifaceSec, kinds)
	maps.DeleteFunc(devices, func(name string, device ni.InterfaceDevice) bool {
		return device == (ni.InterfaceDevice{Name: name})
	})
	return slices.Sorted(maps.Keys(devices)), nil
}

func refuseSelectedPattern(leafPath, pattern, prefix string, fits []string) error {
	group := strings.TrimRight(prefix, ".-_") + "-interfaces"
	names := textbuf.Join(fits, " ")
	var tb textbuf.Buffer
	problem := tb.Str(leafPath).Byte(' ').Quoted(pattern).Str(" fits the configured interface ").Str(fits[0]).
		Str(", and would match none of its packets").String()
	why := tb.Reset().Str("A pattern is compared with the names that the system gives its devices, and ").Str(fits[0]).
		Str(" finds its device by mac match or os-name, whatever the system calls it").String()
	fix := tb.Reset().Str("set policy interface-group ").Str(group).Str(" interface [ ").Str(names).
		Str(" ], then set ").Str(leafPath).Str(" @").Str(group).String()
	return opererr.New(problem, why, fix)
}
