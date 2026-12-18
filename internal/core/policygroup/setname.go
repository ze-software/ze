// Design: docs/architecture/config/yang-config-design.md -- Address group set naming and family bound
// Related: dataset.go -- stored address-group dataset codec using DatasetFamilyMax

package policygroup

import (
	"crypto/sha256"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// DatasetFamilyMax bounds the prefixes of one address family in one stored
	// dataset. Both sourced address-groups and IRR datasets enforce this single
	// bound, and with it both families together fit zefs.DatasetValueMax.
	DatasetFamilyMax = 500_000

	// MaxSetNameLen is the nftables kernel limit for set names (NFT_NAME_MAXLEN).
	MaxSetNameLen = 255

	// GroupSetPrefixIPv4, GroupSetPrefixIPv6, GroupSetPrefixIPv4Pair,
	// GroupSetPrefixIPv6Pair, and GroupSetPrefixHash are the deterministic
	// kernel set name prefixes for policy address-groups and address-pair-groups.
	// Pair prefixes use pg2v4_/pg2v6_ so they never collide with pgp_ (port-group).
	GroupSetPrefixIPv4     = "pg4_"
	GroupSetPrefixIPv6     = "pg6_"
	GroupSetPrefixIPv4Pair = "pg2v4_"
	GroupSetPrefixIPv6Pair = "pg2v6_"
	GroupSetPrefixHash     = "pgh_"

	setFamilyIPv4 = "ipv4"
	setFamilyIPv6 = "ipv6"
)

// SetNames returns the deterministic kernel set names for an address-group's
// IPv4 and IPv6 sets. When prefix+groupName exceeds MaxSetNameLen (255 bytes),
// it falls back to pgh_<sha256-hex(KindAddress\x00family\x00groupName)>,
// matching firewall.GroupSetName(policygroup.KindAddress, "ipv4"/"ipv6", groupName)
// byte for byte.
func SetNames(groupName string) (v4, v6 string) {
	return namedGroupSetName(KindAddress, setFamilyIPv4, GroupSetPrefixIPv4, groupName),
		namedGroupSetName(KindAddress, setFamilyIPv6, GroupSetPrefixIPv6, groupName)
}

// PairSetNames returns the deterministic kernel set names for an
// address-pair-group's IPv4 and IPv6 concatenated sets (pg2v4_<name> and
// pg2v6_<name>). When prefix+groupName exceeds MaxSetNameLen (255 bytes), it
// falls back to pgh_<sha256-hex(KindAddressPair\x00family\x00groupName)>.
func PairSetNames(groupName string) (v4, v6 string) {
	return namedGroupSetName(KindAddressPair, setFamilyIPv4, GroupSetPrefixIPv4Pair, groupName),
		namedGroupSetName(KindAddressPair, setFamilyIPv6, GroupSetPrefixIPv6Pair, groupName)
}

func namedGroupSetName(kind, family, prefix, groupName string) string {
	var tb textbuf.Buffer
	candidate := tb.Str(prefix).Str(groupName).String()
	if len(candidate) <= MaxSetNameLen {
		return candidate
	}
	tb.Reset().Str(kind).Byte(0).Str(family).Byte(0).Str(groupName)
	sum := sha256.Sum256(tb.Bytes())
	return tb.Reset().Str(GroupSetPrefixHash).Hex(sum[:]).String()
}
