// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: register_reference.go -- reference source and definition registration

package policy

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	portGroupPath      = RootName + "/" + policygroup.KindPort + "[*]"
	interfaceGroupPath = RootName + "/" + policygroup.KindInterface + "[*]"
	markGroupPath      = RootName + "/" + policygroup.KindMark + "[*]"
	macGroupPath       = RootName + "/" + policygroup.KindMAC + "[*]"
)

type typedGroupSpec struct {
	kind       string
	leaf       string
	checkEntry func(leaf, value string) error
	checkMatch func(leaf, value string) error
}

var (
	portGroupSpec = typedGroupSpec{
		kind: policygroup.KindPort,
		leaf: policygroup.LeafPort,
		checkEntry: func(leaf, value string) error {
			_, err := policygroup.ParsePortEntry(leaf, value)
			return err
		},
		checkMatch: func(leaf, value string) error {
			_, err := policygroup.ParsePortMatchLiteral(leaf, value)
			return err
		},
	}
	interfaceGroupSpec = typedGroupSpec{
		kind:       policygroup.KindInterface,
		leaf:       policygroup.LeafInterface,
		checkEntry: policygroup.CheckInterfaceEntry,
		checkMatch: policygroup.CheckInterfaceMatchLiteral,
	}
	markGroupSpec = typedGroupSpec{
		kind: policygroup.KindMark,
		leaf: policygroup.LeafMark,
		checkEntry: func(leaf, value string) error {
			_, err := policygroup.ParseMarkEntry(leaf, value)
			return err
		},
		checkMatch: func(leaf, value string) error {
			_, err := policygroup.ParseMarkEntry(leaf, value)
			return err
		},
	}
	macGroupSpec = typedGroupSpec{
		kind: policygroup.KindMAC,
		leaf: policygroup.LeafMAC,
		checkEntry: func(leaf, value string) error {
			_, err := policygroup.ParseMACEntry(leaf, value)
			return err
		},
		checkMatch: func(leaf, value string) error {
			_, err := policygroup.ParseMACEntry(leaf, value)
			return err
		},
	}
)

// validatePortGroup checks name and member-list structure even on an unused
// definition with no ports. The reference walk checks each port value.
func validatePortGroup(entry *config.Tree, name string) error {
	return policygroup.CheckTypedGroupStructure(policygroup.KindPort, name, entry.ToPluginMap())
}

// validateInterfaceGroup checks name and member-list structure even on an
// unused definition with no interfaces. The reference walk checks each name.
func validateInterfaceGroup(entry *config.Tree, name string) error {
	return policygroup.CheckTypedGroupStructure(policygroup.KindInterface, name, entry.ToPluginMap())
}

// validateMarkGroup checks name and member-list structure even on an unused
// definition with no marks. The reference walk checks each mark value.
func validateMarkGroup(entry *config.Tree, name string) error {
	return policygroup.CheckTypedGroupStructure(policygroup.KindMark, name, entry.ToPluginMap())
}

// validateMACGroup checks name and member-list structure even on an unused
// definition with no MAC addresses. The reference walk checks each MAC value.
func validateMACGroup(entry *config.Tree, name string) error {
	return policygroup.CheckTypedGroupStructure(policygroup.KindMAC, name, entry.ToPluginMap())
}

func portGroupReference(root map[string]any, at []string, ctx yang.ReferenceContext) yang.ReferenceAnswer {
	return typedGroupReference(portGroupSpec, root, at, ctx)
}

func interfaceGroupReference(root map[string]any, at []string, ctx yang.ReferenceContext) yang.ReferenceAnswer {
	return typedGroupReference(interfaceGroupSpec, root, at, ctx)
}

func markGroupReference(root map[string]any, at []string, ctx yang.ReferenceContext) yang.ReferenceAnswer {
	return typedGroupReference(markGroupSpec, root, at, ctx)
}

func macGroupReference(root map[string]any, at []string, ctx yang.ReferenceContext) yang.ReferenceAnswer {
	return typedGroupReference(macGroupSpec, root, at, ctx)
}

func typedGroupReference(spec typedGroupSpec, root map[string]any, at []string, ctx yang.ReferenceContext) yang.ReferenceAnswer {
	definition := len(at) == 4 && at[0] == RootName && at[1] == spec.kind && at[3] == spec.leaf
	section, ok := root[RootName].(map[string]any)
	if !ok {
		section = map[string]any{}
	}
	lookup := policygroup.FromSection(section)
	if ctx.IsKey {
		at = at[:len(at)-2]
	}
	leaf := typedLeafPath(at)
	var answer yang.ReferenceAnswer
	if !definition {
		answer.EmptyList = policygroup.TypedEmptyListError(spec.kind, leaf)
	}
	if ctx.Completion && !definition {
		for _, entry := range configvalue.ListEntries(section[spec.kind]) {
			if policygroup.ValidName(entry.Key) {
				answer.Names = append(answer.Names, "@"+entry.Key)
			}
		}
	}
	answer.Check = func(value string) error {
		return checkTypedGroupValue(spec, definition, leaf, value, lookup, ctx)
	}
	return answer
}

func checkTypedGroupValue(spec typedGroupSpec, definition bool, leaf, value string, lookup policygroup.Lookup, ctx yang.ReferenceContext) error {
	name, isRef := strings.CutPrefix(value, "@")
	if definition {
		if !isRef {
			return spec.checkEntry(leaf, value)
		}
		if policygroup.ValidName(name) {
			return policygroup.NestedTypedGroupError(spec.kind, leaf, name)
		}
		return policygroup.InvalidTypedRefError(spec.kind, leaf, value)
	}
	if !isRef {
		return spec.checkMatch(leaf, value)
	}
	if !policygroup.ValidName(name) {
		return policygroup.InvalidTypedRefError(spec.kind, leaf, value)
	}
	if ctx.LeftOut != nil {
		if cause := ctx.LeftOut([]string{RootName, spec.kind, name}); cause != nil {
			return cause
		}
	}
	group, found := lookup.Group(spec.kind, name)
	if !found {
		return policygroup.UnknownTypedGroupError(spec.kind, leaf, name, policygroup.OtherKinds(lookup, spec.kind, name))
	}
	if len(policygroup.TypedGroupMembers(group[spec.leaf])) == 0 {
		return policygroup.EmptyTypedGroupError(spec.kind, leaf, name)
	}
	return nil
}

func typedLeafPath(at []string) string {
	var path textbuf.Buffer
	for i, word := range at {
		if i > 0 {
			path.Byte(' ')
		}
		path.Str(configtext.QuoteCommandWord(word))
	}
	return path.String()
}
