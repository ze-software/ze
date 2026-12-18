// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: register_reference.go -- reference source and definition registration

package policy

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	addressGroupList   = "address-group"
	addressGroupPath   = RootName + "/" + addressGroupList + "[*]"
	addressGroupSource = "policy-address-group"
	cidrSourceNode     = "cidr"
	nobody             = "none"
)

// validateAddressGroup runs even on an unused definition with no cidr.
// The reference walk checks each actual cidr value separately.
func validateAddressGroup(entry *config.Tree, name string) error {
	if !policygroup.ValidName(name) {
		return policygroup.NameError(name)
	}
	_, err := policygroup.Source(name, entry.ToPluginMap())
	return err
}

// addressGroupReference checks one leaf in the candidate snapshot. It never
// reads a live dataset. A registered source supplies membership by its presence.
func addressGroupReference(root map[string]any, at []string, ctx yang.ReferenceContext) yang.ReferenceAnswer {
	definition := len(at) == 4 && at[0] == RootName && at[1] == addressGroupList && at[3] == cidrSourceNode
	section, ok := root[RootName].(map[string]any)
	if !ok {
		// This is the whole candidate, so an omitted section means
		// there are no groups. A missing plugin delivery is different.
		section = map[string]any{}
	}
	lookup := policygroup.FromSection(section)
	if ctx.IsKey {
		// rename and delete both address a list entry by its key.
		at = at[:len(at)-2]
	}
	var path textbuf.Buffer
	for i, word := range at {
		if i > 0 {
			path.Byte(' ')
		}
		path.Str(configtext.QuoteCommandWord(word))
	}
	leaf := path.String()
	var answer yang.ReferenceAnswer
	if !definition && !ctx.PacketSetTargetOnly {
		answer.EmptyList = policygroup.EmptyListError(leaf)
	}
	if ctx.Completion && !definition {
		for _, entry := range configvalue.ListEntries(section[addressGroupList]) {
			if !policygroup.ValidName(entry.Key) {
				continue
			}
			_, isPacketSet, isPacketSetTarget, isStored := inspectGroupCapability(entry.Key, entry.Fields)
			if ctx.PacketSetTargetOnly {
				if !isPacketSetTarget {
					continue
				}
				answer.Names = append(answer.Names, "@"+entry.Key)
				continue
			}
			if isPacketSet && !ctx.ReadsPacketSetAddressGroups {
				continue
			}
			if isStored && !ctx.ReadsSourcedAddressGroups {
				continue
			}
			answer.Names = append(answer.Names, "@"+entry.Key)
		}
	}
	if ctx.Completion && !ctx.IsKey && !ctx.PacketSetTargetOnly && ctx.LeafListSize == 0 {
		answer.Names = append(answer.Names, nobody)
	}
	emptyChecked := false
	answer.Check = func(value string) error {
		if ctx.PacketSetTargetOnly {
			return checkPacketSetTarget(leaf, value, lookup, ctx.LeftOut)
		}
		if value == nobody {
			if ctx.IsKey {
				return policygroup.NoneKeyError(leaf)
			}
			if ctx.LeafListSize > 1 {
				return policygroup.NoneBesideMembersError(leaf)
			}
			return nil
		}
		name, ref := strings.CutPrefix(value, "@")
		if !ref {
			return policygroup.CheckLiteral(leaf, value, ctx.Values, ctx.IsKey)
		}
		if !policygroup.ValidName(name) {
			return policygroup.CheckLiteral(leaf, value, ctx.Values, ctx.IsKey)
		}
		if definition {
			return policygroup.NestedGroupError(leaf, name)
		}
		if ctx.LeftOut != nil {
			if cause := ctx.LeftOut([]string{RootName, addressGroupList, name}); cause != nil {
				return cause
			}
		}
		group, found := lookup.Group(addressGroupList, name)
		if !found {
			return policygroup.UnknownGroupError(leaf, name)
		}
		sourceNode, isPacketSet, _, isStored := inspectGroupCapability(name, group)
		if isPacketSet && !ctx.ReadsPacketSetAddressGroups {
			return packetSetGroupError(leaf, name, sourceNode)
		}
		if isStored && !ctx.ReadsSourcedAddressGroups {
			return sourcedGroupError(leaf, name, sourceNode)
		}
		// Judge the whole list only once, at its first value. Other
		// values can still report their own individual errors.
		if ctx.IsKey {
			if !ctx.FirstKey {
				return nil
			}
		}
		// Another union branch (such as "any") sits beside these values in
		// the same leaf-list or keyed list, so the list does not name only empty groups.
		if len(ctx.Values) < ctx.SiblingCount {
			return nil
		}
		if emptyChecked {
			return nil
		}
		if len(ctx.Values) == 0 {
			return nil
		}
		if value != ctx.Values[0] {
			return nil
		}
		emptyChecked = true
		return checkEmptyGroups(leaf, ctx.Values, lookup)
	}
	return answer
}

// checkEmptyGroups leaves a missing group to its own reference check and
// an invalid definition to its own validator. At start the next pass will
// then have the definition's original refusal for every reference to it.
func checkEmptyGroups(leaf string, values []string, lookup policygroup.Lookup) error {
	names := emptyGroupNames(values, lookup)
	if len(names) == 0 {
		return nil
	}
	return policygroup.OnlyEmptyError(leaf, names)
}

func emptyGroupNames(values []string, lookup policygroup.Lookup) []string {
	var names []string
	for _, token := range values {
		name, ref := strings.CutPrefix(token, "@")
		// refuse-by-default: guards addressGroupReference -- a literal rules out an all-group list and is checked on its own turn.
		if !ref {
			return nil
		}
		// refuse-by-default: guards addressGroupReference -- an invalid group name gets its own literal refusal.
		if !policygroup.ValidName(name) {
			return nil
		}
		group, found := lookup.Group(addressGroupList, name)
		// refuse-by-default: guards addressGroupReference -- the missing token gets its own unknown or left-out refusal.
		if !found {
			return nil
		}
		node, err := policygroup.Source(name, group)
		// refuse-by-default: guards validateAddressGroup -- the definition reports its own source error before startup checks its users again.
		if err != nil {
			return nil
		}
		// refuse-by-default: guards addressGroupReference -- a populated group rules out an empty-only list.
		if node != "" {
			return nil
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// inspectGroupCapability classifies group into a packet-set source (such as
// dynamic or external) or a stored-feed source (such as url, dns, or country).
// isPacketSetTarget is true only for packet-learned (non-external) packet-set
// sources that add-to-group may write into. Static cidr groups, placeholders,
// and invalid definitions (which validateAddressGroup reports) return
// ("", false, false, false).
func inspectGroupCapability(name string, group map[string]any) (sourceNode string, isPacketSet, isPacketSetTarget, isStored bool) {
	node, err := policygroup.Source(name, group)
	// refuse-by-default: guards validateAddressGroup -- the definition reports its own source error before startup checks its users again.
	if err != nil {
		return "", false, false, false
	}
	if node == "" {
		return "", false, false, false
	}
	if node == cidrSourceNode {
		return "", false, false, false
	}
	if policygroup.IsPacketSetSource(node) {
		spec, ok, parseErr := policygroup.ParsePacketSet(name, group)
		// refuse-by-default: guards validateAddressGroup -- a malformed packet-set definition reports its own error at validation time and is excluded from add-to-group targets.
		if parseErr != nil {
			return node, true, false, false
		}
		// refuse-by-default: guards validateAddressGroup -- an unparsed packet-set source is excluded from add-to-group targets until its definition validates.
		if !ok {
			return node, true, false, false
		}
		return node, true, !spec.External, false
	}
	return node, false, false, true
}

// checkPacketSetTarget validates a leaf carrying ze:packet-set-address-group-target
// (such as firewall add-to-group group). It requires an @<name> reference to a
// defined, valid packet-learned (non-external) dynamic policy address-group.
func checkPacketSetTarget(leaf, value string, lookup policygroup.Lookup, leftOut func([]string) error) error {
	if value == nobody {
		return packetSetTargetNonRefError(leaf, value)
	}
	name, ref := strings.CutPrefix(value, "@")
	if !ref {
		return packetSetTargetNonRefError(leaf, value)
	}
	if !policygroup.ValidName(name) {
		return packetSetTargetNonRefError(leaf, value)
	}
	if leftOut != nil {
		if cause := leftOut([]string{RootName, addressGroupList, name}); cause != nil {
			return cause
		}
	}
	group, found := lookup.Group(addressGroupList, name)
	if !found {
		return packetSetUnknownTargetError(leaf, name)
	}
	spec, isPacketSet, err := policygroup.ParsePacketSet(name, group)
	if err != nil {
		return err
	}
	if !isPacketSet {
		sourceNode, _ := policygroup.Source(name, group)
		return packetSetNonDynamicTargetError(leaf, name, sourceNode)
	}
	if spec.External {
		return packetSetNonDynamicTargetError(leaf, name, spec.Source)
	}
	return nil
}

// sourcedGroupError builds the G-4 operator refusal when a leaf that does not
// read sourced address groups references one.
func sourcedGroupError(leaf, name, sourceNode string) error {
	var tb textbuf.Buffer
	problem := tb.Str("address group ").Str(name).Str(" uses member source ").Str(sourceNode).
		Str(", which ").Str(leaf).Str(" does not read").String()
	why := tb.Reset().Str("address group ").Str(name).Str(" takes its members from ").Str(sourceNode).
		Str(" and they change without a commit, and ").Str(leaf).Str(" reads members only from the commit.").String()
	fix := tb.Reset().Str("name a group with cidr members, or remove @").Str(name).Str(" from ").Str(leaf).String()
	return opererr.New(problem, why, fix)
}

// packetSetGroupError builds the operator refusal when a leaf without
// ze:packet-set-address-group-reader references a dynamic (packet-set) group.
func packetSetGroupError(leaf, name, sourceNode string) error {
	var tb textbuf.Buffer
	problem := tb.Str("address group ").Str(name).Str(" uses packet-set source ").Str(sourceNode).
		Str(", which ").Str(leaf).Str(" does not read").String()
	why := tb.Reset().Str("address group ").Str(name).Str(" learns addresses in the firewall packet path, and ").
		Str(leaf).Str(" only accepts literals or static/stored address groups.").String()
	fix := tb.Reset().Str("use a literal prefix or a cidr, dns, url, or country address group, or delete ").
		Str(leaf).Str(" @").Str(name).String()
	return opererr.New(problem, why, fix)
}

func packetSetTargetNonRefError(leaf, value string) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" value ").Quoted(value).Str(" is not a dynamic policy address-group reference").String()
	why := "Packet insertion requires an @<name> reference to a policy address-group configured with dynamic; literals and none cannot receive learned addresses."
	fix := tb.Reset().Str("set policy address-group <name> dynamic { family ipv4; timeout 60; size 4096; }, then set ").
		Str(leaf).Str(" @<name>").String()
	return opererr.New(problem, why, fix)
}

func packetSetUnknownTargetError(leaf, name string) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" targets unknown address group @").Str(name).String()
	why := tb.Reset().Str("no policy address-group ").Str(name).Str(" is defined.").String()
	fix := tb.Reset().Str("set policy address-group ").Str(name).
		Str(" dynamic { family ipv4; timeout 60; size 4096; }").String()
	return opererr.New(problem, why, fix)
}

func packetSetNonDynamicTargetError(leaf, name, sourceNode string) error {
	var tb textbuf.Buffer
	kindDesc := "an empty placeholder"
	if sourceNode != "" {
		kindDesc = "source " + sourceNode
	}
	problem := tb.Str(leaf).Str(" targets @").Str(name).Str(", which uses ").Str(kindDesc).Str(" instead of dynamic").String()
	why := "Packet insertion can only add addresses to a policy address-group configured with dynamic."
	fix := tb.Reset().Str("configure a dynamic policy address-group (set policy address-group <name> dynamic { family ipv4; timeout 60; size 4096; }) and set ").
		Str(leaf).Str(" @<name>").String()
	return opererr.New(problem, why, fix)
}
