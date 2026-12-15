// Design: docs/architecture/config/yang-config-design.md -- Address group set naming tests

package policygroup

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// VALIDATES: SetNames emits pg4_/pg6_ up to MaxSetNameLen (255 bytes) and falls
// back to pgh_<sha256(KindAddress\x00family\x00groupName)> past 255 bytes.
// PREVENTS: owner enricher and firewall set lowering disagreeing on kernel set names (AC-25).
func TestSetNamesDeclaredOnce(t *testing.T) {
	v4, v6 := SetNames("drop-list")
	if v4 != "pg4_drop-list" || v6 != "pg6_drop-list" {
		t.Fatalf("short SetNames = (%q, %q), want (pg4_drop-list, pg6_drop-list)", v4, v6)
	}

	// Exact 255-byte boundary keeps the readable prefix form.
	name251 := strings.Repeat("a", MaxSetNameLen-len(GroupSetPrefixIPv4))
	v4, v6 = SetNames(name251)
	if len(v4) != MaxSetNameLen || v4 != GroupSetPrefixIPv4+name251 {
		t.Fatalf("255-byte v4 = len %d (%q)", len(v4), v4)
	}
	if len(v6) != MaxSetNameLen || v6 != GroupSetPrefixIPv6+name251 {
		t.Fatalf("255-byte v6 = len %d (%q)", len(v6), v6)
	}

	// 256-byte candidate hashes KindAddress + NUL + family + NUL + groupName,
	// matching firewall.GroupSetName(policygroup.KindAddress, "ipv4"/"ipv6", name).
	name252 := strings.Repeat("a", MaxSetNameLen-len(GroupSetPrefixIPv4)+1)
	v4, v6 = SetNames(name252)
	sum4 := sha256.Sum256([]byte(KindAddress + "\x00ipv4\x00" + name252))
	sum6 := sha256.Sum256([]byte(KindAddress + "\x00ipv6\x00" + name252))
	want4 := GroupSetPrefixHash + hex.EncodeToString(sum4[:])
	want6 := GroupSetPrefixHash + hex.EncodeToString(sum6[:])
	if v4 != want4 {
		t.Fatalf("hashed v4 = %q, want %q", v4, want4)
	}
	if v6 != want6 {
		t.Fatalf("hashed v6 = %q, want %q", v6, want6)
	}
	if v4 == v6 {
		t.Fatal("IPv4 and IPv6 hashed set names collided")
	}
}
