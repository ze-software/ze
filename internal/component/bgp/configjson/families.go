// Design: docs/architecture/config/syntax.md -- BGP config JSON traversal helpers
// Related: traverse.go -- the peer walk whose peer and group maps this reads

package configjson

import (
	"slices"

	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// familyIgnoreMismatch is the sibling key of the session family list that is
// not an address family. parseFamiliesFromTree
// (internal/component/bgp/reactor/config.go) skips it by name, and so does
// this walk: a family named after it does not exist.
const familyIgnoreMismatch = "ignore-mismatch"

// familyModeDisable is the "mode" value that takes a family out of the
// session. ze-bgp-conf.yang says of it: "disable does not advertise it".
const familyModeDisable = "disable"

// SessionFamilies returns the address families the peer's SESSION carries,
// which is the set the reactor negotiates for it.
//
// It answers the same question as parseFamiliesFromTree
// (internal/component/bgp/reactor/config.go) and MUST answer it the same way,
// because a family named in a Graceful Restart capability but absent from the
// session promises a peer that Ze preserves routes the session cannot carry
// (RFC 4724 Section 3). Two readers of one list is already one too many; they
// disagreeing is the defect this shape exists to prevent.
//
// So two rules come from that reader rather than from this package. A group's
// families are MERGED into the peer's rather than replaced by them, because
// deepMergeAt (internal/component/bgp/config/resolve.go) merges the resolved
// tree key by key and the reactor negotiates every key of the result. And an
// entry whose mode is "disable" is dropped, because the reactor skips it and
// the session therefore never negotiates that family.
//
// The mode is read from the peer's entry first and from the group's only when
// the peer's states none, which is what the deep merge produces for that leaf.
//
// A peer that configures no family at all carries the implicit family, and
// that name comes from capability.FamilyImplicit rather than from a literal
// here: Negotiate substitutes exactly that family for a side advertising no
// Multiprotocol capability, so a second spelling of it would be a second
// declaration of one fact.
func SessionFamilies(peerMap, groupMap map[string]any) []string {
	peerEntries := sessionFamilyEntries(peerMap)
	groupEntries := sessionFamilyEntries(groupMap)

	named := make(map[string]struct{}, len(peerEntries)+len(groupEntries))
	for key := range groupEntries {
		named[key] = struct{}{}
	}
	for key := range peerEntries {
		named[key] = struct{}{}
	}

	families := make([]string, 0, len(named))
	for key := range named {
		if key == familyIgnoreMismatch {
			continue
		}
		mode := familyEntryMode(peerEntries[key])
		if mode == "" {
			mode = familyEntryMode(groupEntries[key])
		}
		if mode == familyModeDisable {
			continue
		}
		families = append(families, key)
	}
	if len(families) == 0 {
		return []string{capability.FamilyImplicit.String()}
	}
	// Sorted so one configuration always produces one order: bgp-gr encodes
	// its code-64 and code-71 tuples from it.
	slices.Sort(families)
	return families
}

// sessionFamilyEntries returns the raw session family list of a peer or group
// config map, keyed by family name.
//
// The list sits under "session", beside "capability"
// (/bgp/peer/session/family, ze-bgp-conf.yang), which is the same level
// configjson.GetCapability reads from. "family" is a YANG list keyed by
// "name", and a list is lowered to a map from key to entry body
// ((*Tree).toMap, internal/component/config/tree.go), so the names are the
// keys.
//
// The map is returned rather than a name slice because the entry BODY carries
// the "mode" leaf that decides whether the session has the family at all, and
// configvalue.ListEntries cannot be used here: it drops an entry whose body is
// not a map, and `ipv4/unicast disable;` is written exactly that way.
func sessionFamilyEntries(m map[string]any) map[string]any {
	session, ok := m["session"].(map[string]any)
	// refuse-by-default: guards SessionFamilies -- peer without a session block carries no explicit family entries
	if !ok {
		return nil
	}
	entries, ok := session["family"].(map[string]any)
	// refuse-by-default: guards SessionFamilies -- session without a family list falls back to the implicit family
	if !ok {
		return nil
	}
	return entries
}

// familyEntryMode reads the "mode" of one session family entry, which the
// operator can write as the entry's own value or as a leaf inside its body.
// An entry that states no mode answers "", which is not the same as "enable":
// the caller needs the difference to let a peer's silence fall through to its
// group.
func familyEntryMode(entry any) string {
	switch v := entry.(type) {
	case string:
		return v
	case map[string]any:
		mode, _ := v["mode"].(string)
		return mode
	}
	return ""
}
