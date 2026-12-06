// Design: docs/architecture/core-design.md -- ExaBGP migration orchestration
// Overview: migrate.go -- migrateCapability, which does the translating
// Related: docs/architecture/config/deprecated-options.md -- the operator-facing page
//
// Upstream: ExaBGP src/exabgp/bgp/message/open/capability/ -- the keywords a
// neighbor's capability block can hold.
//
// A keyword in an ExaBGP `capability { ... }` block that migrateCapability has
// no branch for used to VANISH: the function reads the keywords it knows and
// copies nothing else, so the migrated config asked for less than the ExaBGP
// config did and the operator was told nothing. That is the failure
// `ai/rules/principles.md` names first, and it was reached three ways at once:
// `multi-session` and `operational` were refused by name, `aigp` was dropped in
// silence (`plan/journal/silent-fall-through.md`), and any keyword ExaBGP grows
// next would be dropped in silence too.
//
// So the set is derived rather than listed. migrateCapability declares the
// keywords it translates, this file reads that declaration, and every other key
// in the block reaches a warning naming the peer. Two of them are worth knowing
// about by name, and each comes from an IETF draft that expired without
// becoming an RFC:
//
//	multi-session  draft-ietf-idr-bgp-multisession-07, expired 2013-03-16.
//	               Section 4 assigns capability code 68.
//	operational    draft-ietf-idr-operational-message-00, expired 2012-09-01.
//	               Section 9 requests a capability code and a message type from
//	               IANA and neither was ever allocated, so ExaBGP fills both
//	               with private values of its own (capability 0xB9, marked
//	               "ExaBGP only" in capability.py, and message type 0x06,
//	               marked "Not IANA assigned yet" in message.py).
//
// The migration CONVERTS the rest of the config and warns. It refused the whole
// config for those two until 2026-09-06, which converted nothing at all for an
// operator whose only unconvertible line was one expired draft.

package migration

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	exabgpDiffDocPath = "docs/exabgp/exabgp-differences.md"
	capMultiSession   = "multi-session"
	capOperational    = "operational"
	capAIGP           = "aigp"
)

// documentedDifferenceCapabilities are ExaBGP capability keywords that Ze
// deliberately does not support per docs/exabgp/exabgp-differences.md.
var documentedDifferenceCapabilities = []string{capMultiSession, capOperational}

// warnOnlyUntranslatedCapabilities are capability keywords that emit a warning
// without aborting migration: documented differences plus `aigp` (ExaBGP's
// capability-block knob for RFC 7311, which has no BGP OPEN capability code).
// Any other unrecognized key in a capability block is left unconsumed so the
// consumption ledger refuses it.
var warnOnlyUntranslatedCapabilities = []string{capMultiSession, capOperational, capAIGP}

// untranslatedCapabilities answers the keys of an ExaBGP capability block that
// migrateCapability does not translate, in the order the block declares them.
// The answer is empty when every key is translated.
func untranslatedCapabilities(srcCap *config.Tree) []string {
	if srcCap == nil {
		return nil
	}

	translated := make(map[string]bool, len(capabilityEnableFields)+len(capabilityValueFields)+3)
	for _, field := range capabilityEnableFields {
		translated[field] = true
	}
	for _, field := range capabilityValueFields {
		translated[field] = true
	}
	translated["asn4"] = true
	translated["add-path"] = true
	translated["nexthop"] = true

	var untranslated []string
	// One keyword reaches three different stores. A typed leaf
	// (`asn4 enable;`) lands in Values(); a ze:syntax "flex" node written with
	// a word (`multi-session enable;`, `graceful-restart 360;`) lands in
	// MultiValueNames(); one written with a block (`add-path { send true; }`)
	// lands in ContainerNames(). All three are keys of the same block, so all
	// three are read.
	seen := make(map[string]bool)
	for _, names := range [][]string{srcCap.Values(), srcCap.MultiValueNames(), srcCap.ContainerNames()} {
		for _, name := range names {
			if translated[name] {
				continue
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			untranslated = append(untranslated, name)
		}
	}
	return untranslated
}

// untranslatedCapabilityWarning marks warn-only untranslated capability
// keywords (`multi-session`, `operational`, `aigp`) consumed in ledger and
// answers one warning naming them (and docs/exabgp/exabgp-differences.md for
// documented differences), or "" when the block holds none. Any other
// unrecognized capability keyword is left unconsumed so the ledger refuses it.
func untranslatedCapabilityWarning(srcCap *config.Tree, peerName string, ledger *consumptionLedger) string {
	untranslated := untranslatedCapabilities(srcCap)
	if len(untranslated) == 0 {
		return ""
	}

	var warned []string
	hasDocDiff := false
	for _, name := range untranslated {
		if !slices.Contains(warnOnlyUntranslatedCapabilities, name) {
			continue
		}
		warned = append(warned, name)
		if slices.Contains(documentedDifferenceCapabilities, name) {
			hasDocDiff = true
		}
		ledger.markValue(srcCap, name)
		if srcCap.GetContainer(name) != nil {
			ledger.markContainerSubtree(srcCap, name)
		}
	}
	if len(warned) == 0 {
		return ""
	}

	var message textbuf.Buffer
	message.Str("peer ").Str(peerName).Str(": the capability block asks for ")
	for index, name := range warned {
		if index > 0 {
			message.Str(", ")
		}
		message.Byte('"').Str(name).Byte('"')
	}
	message.Str(", which `ze exabgp migrate` does not translate, so the migrated config does not ask for ")
	if len(warned) == 1 {
		message.Str("it")
	} else {
		message.Str("them")
	}
	if hasDocDiff {
		message.Str(" (documented difference: see ").Str(exabgpDiffDocPath).Byte(')')
	}
	return message.String()
}

// operationalBlockWarning marks a neighbor-level `operational { ... }` block
// consumed in ledger and returns a documented-difference notice naming
// docs/exabgp/exabgp-differences.md, or "" when the neighbor has no such block.
func operationalBlockWarning(src *config.Tree, peerName string, ledger *consumptionLedger) string {
	if src == nil {
		return ""
	}
	if src.GetContainer(capOperational) == nil {
		return ""
	}
	ledger.markContainerSubtree(src, capOperational)

	var message textbuf.Buffer
	message.Str("peer ").Str(peerName).
		Str(`: the neighbor "operational" block is not translated because Ze does not support the BGP OPERATIONAL message (documented difference: see `).
		Str(exabgpDiffDocPath).Byte(')')
	return message.String()
}
