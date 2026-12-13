// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: resolve.go -- list and reference errors shared with validation

package policygroup

import (
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// EmptyListError rejects a present consumer list with no member.
func EmptyListError(leaf string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(leaf).Str(" is an empty list").String(),
		"an empty address list means nothing on its own",
		tb.Reset().Str("set ").Str(leaf).Str(" none, to admit or match nobody, or delete ").Str(leaf).Str(", for no restriction").String(),
	)
}

// NoneBesideMembersError names the two ways to restore an unambiguous list.
func NoneBesideMembersError(leaf string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(leaf).Str(" lists none beside other members").String(),
		"none stands alone because it matches nobody.",
		tb.Reset().Str("delete ").Str(leaf).Str(" none, or delete the other members of ").Str(leaf).String(),
	)
}

// UnknownGroupError takes the name without its @.
func UnknownGroupError(leaf, name string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(leaf).Str(" names @").Str(name).String(),
		tb.Reset().Str("no address group ").Str(name).Str(" is defined.").String(),
		tb.Reset().Str("set policy address-group ").Str(name).Str(" cidr <prefix>, or delete ").Str(leaf).Str(" @").Str(name).String(),
	)
}

// NestedGroupError refuses a reference within another group's own members.
func NestedGroupError(leaf, name string) error {
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(leaf).Str(" names @").Str(name).String(),
		"Address groups cannot name other groups.",
		tb.Reset().Str("copy the members of ").Str(name).Str(" into ").Str(leaf).Str(", or name both groups where the group is used").String(),
	)
}

// OnlyEmptyError names every placeholder. Callers MUST pass unprefixed names.
func OnlyEmptyError(leaf string, names []string) error {
	if len(names) == 0 {
		return EmptyListError(leaf)
	}
	var tb textbuf.Buffer
	tb.Str(leaf).Str(" names only empty address groups: ")
	for i, name := range names {
		if i != 0 {
			tb.Str(", ")
		}
		tb.Byte('@').Str(name)
	}
	return opererr.New(
		tb.String(),
		"an empty address group adds no address, so the list would mean nothing on its own",
		tb.Reset().Str("set policy address-group ").Str(names[0]).Str(" cidr <prefix>, to give it members, or set policy address-group ").
			Str(names[0]).Str(" cidr none, to mean nobody, or add another member to ").Str(leaf).String(),
	)
}
