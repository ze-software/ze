// Design: docs/architecture/firewall/README.md -- a pattern over an interface that has a selector
// Related: engine.go -- parseAndVerifyFirewallSections and configureAtStart, the check of a commit and of a start
// Related: binding.go -- the devices of names, which a pattern does not get

package firewall

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// patternSubject is the subject of the finding: it is about the configuration as a whole.
const patternSubject = "configuration"

// refuseSelectedPatterns refuses a rule on a pattern such as "up*" that fits the name of an
// interface with a mac match or an os-name. The kernel compares a pattern with its own names,
// so the rule would match nothing of that interface. A pattern for the sessions that Ze names,
// such as "ppp*", fits no such interface and passes. VPP takes no pattern at all.
//
// running is the config that runs, or nil. A rule that it has already, over the same
// interfaces, passes: a start loaded it and reports it (reportSelectedPatterns), and every
// commit would be refused for it otherwise, also one that has nothing to do with it.
func refuseSelectedPatterns(cfg, running *firewallConfig) error {
	refusals, err := selectedPatternRefusals(cfg)
	if err != nil {
		return err
	}
	if len(refusals) == 0 {
		return nil
	}
	var known []*opererr.Error
	if running != nil {
		if known, err = selectedPatternRefusals(running); err != nil {
			return err
		}
	}
	for _, refusal := range refusals {
		if !slices.ContainsFunc(known, func(k *opererr.Error) bool {
			return k.Problem() == refusal.Problem() && k.Fix() == refusal.Fix()
		}) {
			return refusal
		}
	}
	return nil
}

// selectedPatternRefusals answers one refusal for each rule of cfg on a pattern that fits an
// interface with a selector, in the order of the configuration.
func selectedPatternRefusals(cfg *firewallConfig) ([]*opererr.Error, error) {
	if cfg.Backend != backendKernel {
		return nil, nil
	}
	if cfg.RawData == "" {
		return nil, nil
	}
	selected, err := selectedInterfaces(cfg.InterfaceSection)
	if err != nil {
		return nil, err
	}
	if len(selected) == 0 {
		return nil, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(cfg.RawData), &root); err != nil {
		return nil, fmt.Errorf("firewall config: %w", err)
	}
	var refusals []*opererr.Error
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
				refusals = append(refusals, refuseSelectedPattern(term.path+" when "+leaf, pattern, prefix, fits))
			}
		}
	}
	return refusals, nil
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

func refuseSelectedPattern(leafPath, pattern, prefix string, fits []string) *opererr.Error {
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

// reportSelectedPatterns says for a configuration that runs what refuseSelectedPatterns says
// for a commit. A start MUST NOT refuse it: the router would be without every other rule. The
// finding goes when a configuration without such a rule runs.
func reportSelectedPatterns(cfg *firewallConfig, log *slog.Logger) {
	err := refuseSelectedPatterns(cfg, nil)
	if err == nil {
		report.ClearWarning(reportSourceFirewall, codeDoctorFirewallInterfacePattern, patternSubject)
		return
	}
	fix := "ze config validate"
	if refusal, ok := errors.AsType[*opererr.Error](err); ok && len(refusal.Fix()) <= report.FixMax {
		fix = refusal.Fix() // One that names very many interfaces is too long for the report.
	}
	log.Warn("firewall: a rule names interfaces by a pattern that matches none of their packets. The other rules are loaded",
		"code", codeDoctorFirewallInterfacePattern, "error", err)
	report.RaiseWarningFix(reportSourceFirewall, codeDoctorFirewallInterfacePattern, patternSubject,
		report.FitMessage(err.Error()), fix)
}
