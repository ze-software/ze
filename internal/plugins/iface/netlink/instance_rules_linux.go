// Design: docs/architecture/policyroute/policy-routing.md -- one table of rule priorities
// Overview: ifacenetlink.go -- package hub
// Related: instance_linux.go -- the devices of the instances and their members
// Related: ../../../core/iprule/instance_linux.go -- the encoding of the rules

//go:build linux

package ifacenetlink

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// kernelRule is one rule of iface.InstanceRule in one family.
type kernelRule interface {
	// Is tells whether installed does what this rule does, whoever added it.
	Is(installed *iprule.Installed) bool
	// DeleteFits tells whether the request of Delete fits installed. The kernel deletes
	// the first rule that fits.
	DeleteFits(installed *iprule.Installed) bool
	Add() error
	Delete() error
}

// isOwn reports whether installed is the rule that Add of rule makes and Delete takes
// away. At iprule.LocalPriority that is any rule that does the same. Elsewhere one with
// another protocol belongs to another program, which can remove it at any time.
func isOwn(rule kernelRule, installed *iprule.Installed) bool {
	return rule.Is(installed) && rule.DeleteFits(installed)
}

func ruleFamily(v6 bool) int {
	if v6 {
		return unix.AF_INET6
	}
	return unix.AF_INET
}

// kernelRuleFor refuses a value that names no rule, so that a delete never gets one that
// matches the rules of others.
func kernelRuleFor(rule iface.InstanceRule, family int) (kernelRule, error) {
	switch rule {
	case iface.LocalRule:
		return iprule.Local{Family: family}, nil
	case iface.LocalRuleWithInstance:
		return iprule.Local{Family: family, WithInstance: true}, nil
	case iface.L3mdevRule:
		return iprule.L3mdev{Family: family}, nil
	case iface.InstanceRuleUnspecified:
		return nil, errors.New("iface: no routing rule of a network instance is named")
	}
	return nil, fmt.Errorf("iface: %d names no routing rule of a network instance", rule)
}

// instanceRuleOf answers which rule of iface.InstanceRule does what installed does.
func instanceRuleOf(installed *iprule.Installed) iface.InstanceRule {
	if (iprule.Local{Family: installed.Family}).Is(installed) {
		return iface.LocalRule
	}
	if (iprule.Local{Family: installed.Family, WithInstance: true}).Is(installed) {
		return iface.LocalRuleWithInstance
	}
	if (iprule.L3mdev{Family: installed.Family}).Is(installed) {
		return iface.L3mdevRule
	}
	return iface.InstanceRuleUnspecified
}

// listRules answers iface.ErrAddressFamilyAbsent for a family the kernel has no rules for.
func listRules(v6 bool) ([]iprule.Installed, error) {
	held, err := iprule.List(ruleFamily(v6))
	if err != nil {
		return nil, fmt.Errorf("iface: read the routing rules: %w", namedFamilyError(err))
	}
	return held, nil
}

// namedFamilyError adds iface.ErrAddressFamilyAbsent to the answer of a kernel that has no
// routing rules for the family (EAFNOSUPPORT), or none at all (EOPNOTSUPP).
func namedFamilyError(err error) error {
	for _, absent := range []error{unix.EAFNOSUPPORT, unix.EOPNOTSUPP} {
		if errors.Is(err, absent) {
			return fmt.Errorf("%w: %w", iface.ErrAddressFamilyAbsent, err)
		}
	}
	return err
}

func (b *netlinkBackend) InstanceRules(v6 bool) ([]iface.InstalledRule, error) {
	held, err := listRules(v6)
	if err != nil {
		return nil, err
	}
	rules := make([]iface.InstalledRule, 0, len(held))
	for i := range held {
		installed := &held[i]
		rule := iface.InstalledRule{
			Rule:           instanceRuleOf(installed),
			Priority:       installed.Priority,
			Table:          uint32(installed.Table), //nolint:gosec // decoded from the 32-bit table of the kernel
			Mark:           installed.Mark,
			InputInterface: installed.IifName,
			Protocol:       installed.Protocol,
		}
		if installed.Mask != nil {
			rule.Mask = *installed.Mask
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func (b *netlinkBackend) AddInstanceRule(rule iface.InstanceRule, v6 bool) error {
	family := ruleFamily(v6)
	wanted, err := kernelRuleFor(rule, family)
	if err != nil {
		return err
	}
	// The kernel takes a rule of another protocol for another rule, so without this read
	// it would add a second one at iprule.LocalPriority.
	held, err := iprule.List(family)
	if err != nil {
		return fmt.Errorf("iface: read the routing rules before an add: %w", err)
	}
	for i := range held {
		if isOwn(wanted, &held[i]) {
			return nil
		}
	}
	return wanted.Add()
}

func (b *netlinkBackend) DeleteInstanceRule(rule iface.InstanceRule, v6 bool) error {
	family := ruleFamily(v6)
	unwanted, err := kernelRuleFor(rule, family)
	if err != nil {
		return err
	}
	held, err := iprule.List(family)
	if err != nil {
		return fmt.Errorf("iface: read the routing rules before a delete: %w", err)
	}
	count, front := ownRules(unwanted, held)
	if front != nil {
		refusal := refuseFrontRule(front)
		if rule != iface.LocalRuleWithInstance {
			return refusal
		}
		// A second rule of the local table there changes no lookup.
		logger().Info(refusal.Problem(), "effect", "none: the rule of Ze stays, and changes no route lookup",
			"why", refusal.Why(), "fix", refusal.Fix())
		return nil
	}
	if count == 0 {
		return nil
	}
	if local, isLocal := unwanted.(iprule.Local); isLocal {
		if err := requireOtherLocalRule(local, held); err != nil {
			return err
		}
	}
	for range count {
		if err := unwanted.Delete(); err != nil {
			return err
		}
	}
	return nil
}

// ownRules answers how many rules of held a delete of unwanted has to take. front is the
// first rule with a selector that the kernel would delete in place of one of them, because
// it stands before it, and nil when there is none.
func ownRules(unwanted kernelRule, held []iprule.Installed) (count int, front *iprule.Installed) {
	var selective *iprule.Installed
	for i := range held {
		installed := &held[i]
		if isOwn(unwanted, installed) {
			count++
			front = selective
			continue
		}
		if selective == nil && unwanted.DeleteFits(installed) {
			selective = installed
		}
	}
	return count, front
}

// ipCommand opens a command of iproute2 for the family.
func ipCommand(family int) *textbuf.Buffer {
	command := textbuf.New()
	command.Str("ip ")
	if family == unix.AF_INET6 {
		command.Str("-6 ")
	}
	return command
}

func refuseFrontRule(front *iprule.Installed) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("network instances: Ze cannot delete its routing rule at priority ").Int(int64(front.Priority)).
		Str(", because a rule with a selector stands in front of it")
	fix, exact := front.DeleteCommand()
	if !exact {
		// No command names this rule exactly, so the operator has to look at it.
		fix = ipCommand(front.Family).Str("-details rule show priority ").Int(int64(front.Priority)).String()
	}
	return opererr.New(problem.String(), "the kernel would delete that rule first, and Ze did not make it", fix)
}

// requireOtherLocalRule refuses the delete of a rule of the local table while held lacks
// the one at the other place.
func requireOtherLocalRule(local iprule.Local, held []iprule.Installed) error {
	other := iprule.Local{Family: local.Family, WithInstance: !local.WithInstance}
	for i := range held {
		if other.Is(&held[i]) {
			return nil
		}
	}
	var problem textbuf.Buffer
	problem.Str("network instances: Ze did not delete the rule of the local table at priority ").Int(int64(local.Priority())).
		Str(", because there is none at priority ").Int(int64(other.Priority()))
	fix := ipCommand(local.Family).Str("rule add priority ").Int(int64(other.Priority())).Str(" lookup local").String()
	return opererr.New(problem.String(), "without either of them no packet reaches the addresses of this router", fix)
}
