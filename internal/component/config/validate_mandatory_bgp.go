// Design: docs/architecture/config/yang-config-design.md -- mandatory nodes and ze:required inheritance
// Related: validate_sections.go -- ValidateCustomSections appends these failures
// Related: required.go -- hasNestedMapValue, the presence test ze:required uses
// RFC: standards/rfc/short/rfc7950.md

package config

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bgpSessionPathOf names the global bgp leaves a BGP session consumes, each
// with the path where a peer or a group carries its override. Only a leaf named
// here is excused in a bgp section with no session, which does nothing (owner,
// 2026-10-16). A mandatory global leaf added later with no entry here is
// checked at its own relative path and is required even with no session, so a
// missing entry fails closed.
var bgpSessionPathOf = map[string]string{
	"router-id":         "session/router-id",
	"session/asn/local": "session/asn/local",
}

// bgpMandatoryFailures runs the RFC 7950 Section 7.6.5 mandatory check over the
// whole bgp section, peer and group entries included, and counts a global value
// every BGP session inherits from its group or carries itself as present.
//
// Only the mandatory check is kept. The rest of the bgp walk is withheld for
// the reason knownUnwalkedValidatorSections records, so every other failure
// the walk reports, a custom validator's included, is dropped here.
//
// The inheritance answers for a global node alone, one whose path holds no
// list entry. A node missing inside a peer[...] or group[...] entry stays a
// failure. RFC 7950 Section 7.6.5: "Otherwise, the leaf MUST exist if the
// ancestor node exists in the data tree." The closest ancestor of such a leaf
// that is not a non-presence container is the list entry itself, and the
// entry exists, so the leaf MUST exist in it. ResolveBGPTree does deep-merge
// the bgp defaults and the group's fields into each peer it builds, so a value
// a group sets reaches its peers at run time, but this check does not count
// that: the owner ruling below covers the global router-id and local ASN only.
// A future mandatory peer-level leaf that only the group sets is therefore
// refused, and that case owes an owner ruling when the first such leaf lands.
//
// RFC 7950 Section 7.6.5: "If no such ancestor exists in the schema tree, the
// leaf MUST exist." bgp, bgp/session and bgp/session/asn are non-presence
// containers, so bgp/router-id and bgp/session/asn/local are required whenever
// the bgp section exists. Ze's design lets a group or a peer supply both, and
// ResolveBGPTree layers global, group and peer values into each session, so the
// owner ruled on 2026-10-12 that a value every session resolves counts as
// present (plan/pre-release/spec-config-yang-when-unique-choice.md, AC-2). That
// ruling never covered a bgp section with no peer and no group: it starts no
// session and does nothing, so it requires neither leaf (owner, 2026-10-16;
// EverySessionCarries).
func bgpMandatoryFailures(validator *yang.Validator, tree *Tree) []SectionValidationError {
	var found []SectionValidationError
	for _, block := range BGPBlocks(tree) {
		data := block.Tree.ToMap()
		for _, ve := range validator.ValidateTreeAllModules(string(ConfigTypeBGP), data) {
			if ve.Type != yang.ErrTypeMissing {
				continue
			}
			// Guard: an entry path such as bgp/peer[p1]/required never matches
			// here. EverySessionCarries looks its first segment, peer[p1], up as a
			// field of each session, and no session holds a field named with a list
			// key, so a node missing inside an entry always stays a failure.
			// TestEverySessionCarriesNeverMatchesAnEntryPath holds that.
			if block.Instance == "" {
				if EverySessionCarries(data, ve.Path) {
					continue
				}
				found = append(found, SectionValidationError{Section: string(ConfigTypeBGP), Err: ve})
				continue
			}
			// A named network instance's bgp block always requires an explicit
			// router-id on the block itself (nothing is inherited from top-level bgp).
			if ve.Path == string(ConfigTypeBGP)+"/router-id" {
				found = append(found, instanceMissingRouterIDFailure(block))
				continue
			}
			if EverySessionCarries(data, ve.Path) {
				continue
			}
			found = append(found, rewriteInstanceBGPMandatoryFailure(block, ve))
		}
	}
	return found
}

// instanceMissingRouterIDFailure builds the mandatory-failure entry for a named
// network instance's bgp block that omits router-id.
func instanceMissingRouterIDFailure(block BGPBlock) SectionValidationError {
	var pathTB, msgTB textbuf.Buffer
	pathTB.Str(networkinstance.ConfigRoot).Byte('/').
		Str(networkinstance.InstanceListKey).Byte('[').Str(block.Instance).Str("]/").
		Str(string(ConfigTypeBGP)).Str("/router-id")
	opLeaf := block.OperatorPath + " router-id"
	msgTB.Str(opLeaf).Str(": missing, and every peer needs one\nfix: set ").Str(opLeaf).Str(" <address>")
	return SectionValidationError{
		Section: networkinstance.ConfigRoot,
		Err: yang.ValidationError{
			Path:    pathTB.String(),
			Type:    yang.ErrTypeMissing,
			Message: msgTB.String(),
		},
	}
}

// rewriteInstanceBGPMandatoryFailure rewrites a top-level bgp/... mandatory
// failure into the named network instance's YANG path and operator fix wording.
func rewriteInstanceBGPMandatoryFailure(block BGPBlock, ve yang.ValidationError) SectionValidationError {
	var prefixTB textbuf.Buffer
	instPrefix := prefixTB.Str(networkinstance.ConfigRoot).Byte('/').
		Str(networkinstance.InstanceListKey).Byte('[').Str(block.Instance).Str("]/").String()
	oldPath := ve.Path
	ve.Path = instPrefix + oldPath
	ve.Message = strings.ReplaceAll(ve.Message, oldPath, ve.Path)
	ve.Message = strings.ReplaceAll(ve.Message, "`set bgp ", "`set "+block.OperatorPath+" ")
	return SectionValidationError{Section: networkinstance.ConfigRoot, Err: ve}
}

// isInstanceBGPMandatoryPath reports whether a YANG validation error path under
// the `network` section points inside `network/instance[<name>]/bgp/...`, whose
// mandatory checks are owned by bgpMandatoryFailures so EverySessionCarries and
// the per-instance router-id rule apply consistently without duplicate errors.
func isInstanceBGPMandatoryPath(path string) bool {
	if !strings.HasPrefix(path, networkinstance.ConfigRoot+"/"+networkinstance.InstanceListKey+"[") {
		return false
	}
	return strings.Contains(path, "]/"+string(ConfigTypeBGP)+"/")
}

// EverySessionCarries reports whether every BGP session source in the bgp
// section resolves the global leaf at missingPath (bgp/<relative path>) from
// its own value or its group's. A source is a standalone peer, a peer inside a
// group, a group with no peer, and a dynamic group whether or not it lists
// peers, because a dynamic group is the template its accepted sessions are
// built from.
//
// A section with no source answers true for a leaf bgpSessionPathOf names: no
// session starts, so no session consumes the value: the section does nothing
// and requires neither router-id nor the local ASN (owner, 2026-10-16).
// A peer created at runtime over that section is refused by the reactor when
// it resolves no router-id (createdPeerSettings) or no local AS
// (parsePeerSettings). For any other leaf a section with no source answers
// false, so the global leaf stays required.
func EverySessionCarries(data map[string]any, missingPath string) bool {
	relative := strings.TrimPrefix(missingPath, string(ConfigTypeBGP)+"/")
	sessionPath := relative
	consumed := false
	if p, ok := bgpSessionPathOf[relative]; ok {
		sessionPath = p
		consumed = true
	}
	path := strings.Split(sessionPath, "/")

	sources := 0
	for _, peer := range listEntries(data, "peer") {
		sources++
		if !hasNestedMapValue(peer, path) {
			return false
		}
	}
	for _, group := range listEntries(data, "group") {
		groupCarries := hasNestedMapValue(group, path)
		members := listEntries(group, "peer")
		// A dynamic group is a session source of its own whether or not it
		// lists static members: resolveDynamicGroup builds each accepted
		// session from the bgp defaults and the group's fields, never from a
		// member's, so a value only the members carry never reaches it.
		if len(members) == 0 || IsDynamicBGPGroup(group) {
			sources++
			if !groupCarries {
				return false
			}
		}
		for _, peer := range members {
			sources++
			if groupCarries {
				continue
			}
			if !hasNestedMapValue(peer, path) {
				return false
			}
		}
	}
	if sources == 0 {
		return consumed
	}
	return true
}

// IsDynamicBGPGroup reports whether a bgp group's fields, in the shape
// Tree.ToMap writes, declare it a dynamic group: connection remote ip is the
// literal "dynamic". ResolveBGPTree reads the same test to build the group's
// session template, so the mandatory check and the resolver agree on which
// groups are templates.
func IsDynamicBGPGroup(group map[string]any) bool {
	ip, ok := BGPRemoteIP(group)
	if !ok {
		return false
	}
	return ip == bgpRemoteIPDynamic
}

// listEntries returns the entries of the list named name in data, the shape
// Tree.ToMap writes: a map keyed by the list key, one map per entry.
func listEntries(data map[string]any, name string) []map[string]any {
	list, ok := data[name].(map[string]any)
	if !ok {
		return nil
	}
	entries := make([]map[string]any, 0, len(list))
	for _, v := range list {
		if entry, ok := v.(map[string]any); ok {
			entries = append(entries, entry)
		}
	}
	return entries
}
