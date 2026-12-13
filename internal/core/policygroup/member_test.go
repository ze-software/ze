// Design: docs/architecture/core-design.md -- Firewall literal-prefix input contract
// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: member.go -- shared prefix checks

package policygroup

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: classification preserves the written network length and flags host bits.
// PREVENTS: firewall and policy accepting different literals.
func TestClassifyMember(t *testing.T) {
	for _, tc := range []struct {
		text, network string
		hostBits      bool
		refusal       string
	}{
		{"10.0.0.0/24", "10.0.0.0/24", false, ""},
		{"192.0.2.7", "192.0.2.7/32", false, ""},
		{"2001:db8::1", "2001:db8::1/128", false, ""},
		{"10.0.0.1/24", "10.0.0.0/24", true, ""},
		{"fe80::1%eth0", "", false, "zone identifier"},
		{"not-an-address", "", false, "is not an IPv4 or IPv6 address or prefix"},
		{"192.0.2.7/33", "", false, "is not an IPv4 or IPv6 address or prefix"},
	} {
		p, hostBits, err := Classify("from", tc.text)
		if tc.refusal != "" {
			if err == nil || !strings.Contains(err.Error(), tc.refusal) {
				t.Errorf("%s: want %s, got %v", tc.text, tc.refusal, err)
			}
			continue
		}
		if err != nil || p != netip.MustParsePrefix(tc.network) || hostBits != tc.hostBits {
			t.Errorf("%s: got %v host bits %t, error %v", tc.text, p, hostBits, err)
		}
	}
}

// VALIDATES: the correction restores only networks absent from other members.
// PREVENTS: suggesting a redundant prefix that would itself be refused.
func TestHostBitsRefusalCovered(t *testing.T) {
	for covered, want := range map[bool]string{
		true:  "delete from 10.0.0.1/24",
		false: "delete from 10.0.0.1/24, then set from 10.0.0.0/24",
	} {
		err := HostBitsError("from", "10.0.0.1/24", netip.MustParsePrefix("10.0.0.0/24"), covered)
		got, ok := errors.AsType[*opererr.Error](err)
		if !ok || got.Fix() != want {
			t.Errorf("covered %t: want %q, got %v", covered, want, err)
		}
	}
}

// VALIDATES: coverage considers siblings on either side, including equal networks.
// PREVENTS: a narrower member or the member itself hiding the replacement fix.
func TestCoveredPredicateShared(t *testing.T) {
	ps := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/24"), netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("10.1.0.0/16"), netip.MustParsePrefix("::/0"),
	}
	for i, want := range []bool{true, false, true, false} {
		if Covered(ps, i) != want {
			t.Errorf("coverage of %v, want %t", ps[i], want)
		}
	}
	ps[0] = ps[1]
	if !Covered(ps, 0) || !Covered(ps, 1) {
		t.Error("equal networks must cover each other")
	}
}
