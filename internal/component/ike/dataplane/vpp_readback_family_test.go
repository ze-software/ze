// Design: docs/architecture/ike/ipsec-dataplane-inspection.md -- the address family of a VPP SPD entry
// Related: vpp_readback.go -- vppRestoreSPDFamily, recordedSPDEntriesLocked
// Related: vpp_readback_test.go -- readbackTestChannel, which answers the dumps
//
// VALIDATES: vppBackend.ListPolicies reads an IPv6 SPD entry back as IPv6 when
// VPP v26.06 answers some of its addresses as IPv4, joins Ze's own role to it,
// names both readings of an entry nothing decides, and refuses an entry that
// mixes the families.
// PREVENTS: `show vpn ipsec dataplane policy` failing on every router whose SPD
// holds an entry for all of IPv6, and an IPv6 entry listed as an IPv4 one.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"math"
	"net"
	"net/netip"
	"testing"

	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec_types"
)

const (
	familyTestAny6 = "::/0"
	familyTestMax6 = "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"
	familyTestWAN  = "wan0"
)

// dumpedByVPP answers addr as VPP v26.06 does in ipsec_spd_details: the family
// it was added with is gone, and an address whose first 12 octets are zero comes
// back as IPv4. It is written apart from the product code it checks.
func dumpedByVPP(addr ip_types.Address) ip_types.Address {
	var stored [16]byte
	if addr.Af == ip_types.ADDRESS_IP4 {
		v4 := addr.Un.GetIP4()
		copy(stored[12:], v4[:])
	} else {
		stored = addr.Un.GetIP6()
	}
	for _, octet := range stored[:12] {
		if octet != 0 {
			return ip_types.Address{Af: ip_types.ADDRESS_IP6, Un: ip_types.AddressUnionIP6(stored)}
		}
	}
	return ip_types.Address{
		Af: ip_types.ADDRESS_IP4,
		Un: ip_types.AddressUnionIP4(ip_types.IP4Address(stored[12:])),
	}
}

func dumpEntriesAsVPP(ch *readbackTestChannel) {
	for i := range ch.spdEntries {
		e := &ch.spdEntries[i]
		e.LocalAddressStart = dumpedByVPP(e.LocalAddressStart)
		e.LocalAddressStop = dumpedByVPP(e.LocalAddressStop)
		e.RemoteAddressStart = dumpedByVPP(e.RemoteAddressStart)
		e.RemoteAddressStop = dumpedByVPP(e.RemoteAddressStop)
	}
}

// familyTestAddress keeps the family the text is written in, so "::" is IPv6.
func familyTestAddress(text string) ip_types.Address {
	addr := netip.MustParseAddr(text)
	return ip_types.NewAddress(addr.AsSlice())
}

func familyTestEntry(localStart, localStop, remoteStart, remoteStop string) ipsec_types.IpsecSpdEntry {
	return ipsec_types.IpsecSpdEntry{
		SpdID:              9,
		IsOutbound:         true,
		Policy:             ipsec_types.IPSEC_API_SPD_ACTION_BYPASS,
		Protocol:           vppAnyProtocol,
		LocalAddressStart:  dumpedByVPP(familyTestAddress(localStart)),
		LocalAddressStop:   dumpedByVPP(familyTestAddress(localStop)),
		RemoteAddressStart: dumpedByVPP(familyTestAddress(remoteStart)),
		RemoteAddressStop:  dumpedByVPP(familyTestAddress(remoteStop)),
		LocalPortStop:      math.MaxUint16,
		RemotePortStop:     math.MaxUint16,
	}
}

func selectorText(prefix *net.IPNet, text string) string {
	if prefix == nil {
		return text
	}
	return prefix.String() + text
}

// TestVPPListPoliciesKeepsRolesOfIPv6Entries installs what every router with
// IPsec on VPP holds by default, and reads it back from a VPP that answers `::`
// as 0.0.0.0.
//
// VALIDATES: each IPv6 final entry and each IKE bypass of an IPv6 local address
// is listed with its IPv6 selector and its own role.
// PREVENTS: the refusal "mismatched address families ADDRESS_IP4 and
// ADDRESS_IP6", and a listing that no longer knows its own entries.
func TestVPPListPoliciesKeepsRolesOfIPv6Entries(t *testing.T) {
	ch := &readbackTestChannel{}
	b := &vppBackend{
		ch:              ch,
		resolveVPPIndex: func(string) (uint32, error) { return 3, nil },
		resolveInterfaceAddrs: func(string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("2001:db8::1")}, nil
		},
	}
	if err := b.SetPolicyInterface(familyTestWAN); err != nil {
		t.Fatalf("SetPolicyInterface: %v", err)
	}
	_, any6, err := net.ParseCIDR(familyTestAny6)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []SADir{SADirIn, SADirOut} {
		if err := b.InstallPolicy(SPParams{
			Src: any6, Dst: any6, Dir: dir,
			Action: SPActionDiscard, Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
		}); err != nil {
			t.Fatalf("InstallPolicy(%v): %v", dir, err)
		}
	}
	dumpEntriesAsVPP(ch)

	policies, err := b.ListPolicies()
	if err != nil {
		t.Fatalf("ListPolicies: %v", err)
	}
	finals, bypasses := 0, 0
	for i := range policies {
		p := &policies[i]
		src, dst := selectorText(p.Src, p.SrcRange), selectorText(p.Dst, p.DstRange)
		// This SPD holds entries of two roles, and the default refuses any other.
		//exhaustive:ignore
		switch p.Role {
		case PolicyRoleCatchAll:
			finals++
			if src != familyTestAny6 || dst != familyTestAny6 {
				t.Errorf("final entry = %s -> %s, want ::/0 -> ::/0", src, dst)
			}
		case PolicyRoleIKEBypass:
			bypasses++
			local, remote := src, dst
			if p.Dir == SADirIn {
				local, remote = dst, src
			}
			if local != "2001:db8::1/128" || remote != familyTestAny6 {
				t.Errorf("IKE bypass = local %s remote %s, want 2001:db8::1/128 and ::/0", local, remote)
			}
		default:
			t.Errorf("entry %s -> %s has role %v, want a role Ze recorded", src, dst, p.Role)
		}
	}
	if finals != 2 || bypasses != 4 {
		t.Errorf("finals = %d, IKE bypasses = %d, want 2 and 4", finals, bypasses)
	}
}

// TestVPPListPoliciesRestoresForeignFamily reads entries Ze did not install,
// where only the entry itself can tell the family.
//
// VALIDATES: one address that can only be IPv6 makes the whole entry IPv6, an
// entry in 0.0.0.0/8 that holds none is shown with both readings, and a mix of
// families is refused.
// PREVENTS: a guessed family shown as a fact, and a malformed entry accepted.
func TestVPPListPoliciesRestoresForeignFamily(t *testing.T) {
	cases := []struct {
		name    string
		entry   ipsec_types.IpsecSpdEntry
		wantSrc string
		wantDst string
		wantErr bool
	}{
		{
			name:    "all of IPv6",
			entry:   familyTestEntry("::", familyTestMax6, "::", familyTestMax6),
			wantSrc: familyTestAny6, wantDst: familyTestAny6,
		},
		{
			name:    "a range that starts at the unspecified address",
			entry:   familyTestEntry("::", "2001:db8::1", "2001:db8::", "2001:db8::ff"),
			wantSrc: "::-2001:db8::1", wantDst: "2001:db8::/120",
		},
		{
			name:    "both ends look like IPv4, beside an IPv6 range",
			entry:   familyTestEntry("::", "::ffff:ffff", "2001:db8::", "2001:db8::ff"),
			wantSrc: "::/96", wantDst: "2001:db8::/120",
		},
		{
			name:    "the IPv6 loopback, beside all of IPv6",
			entry:   familyTestEntry("::", familyTestMax6, "::1", "::1"),
			wantSrc: familyTestAny6, wantDst: "::1/128",
		},
		{
			name:    "the IPv6 loopback on both sides",
			entry:   familyTestEntry("::1", "::1", "::1", "::1"),
			wantSrc: "0.0.0.1/32 or ::1/128", wantDst: "0.0.0.1/32 or ::1/128",
		},
		{
			name:    "all of IPv4",
			entry:   familyTestEntry("0.0.0.0", "255.255.255.255", "10.0.0.0", "10.0.0.255"),
			wantSrc: "0.0.0.0/0", wantDst: "10.0.0.0/24",
		},
		{
			name:    "an IPv4 start and an IPv6 stop",
			entry:   familyTestEntry("10.1.0.0", "2001:db8::1", "2001:db8::", "2001:db8::ff"),
			wantErr: true,
		},
		{
			name:    "an IPv6 start and an IPv4 stop",
			entry:   familyTestEntry("2001:db8::", "10.1.0.0", "2001:db8::", "2001:db8::ff"),
			wantErr: true,
		},
		{
			name:    "an IPv4 range beside an IPv6 range",
			entry:   familyTestEntry("10.1.0.0", "10.1.0.255", "2001:db8::", "2001:db8::ff"),
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := &vppBackend{ch: &readbackTestChannel{
				extraSPDs: map[uint32][]ipsec_types.IpsecSpdEntry{9: {tc.entry}},
			}}
			policies, err := b.ListPolicies()
			if tc.wantErr {
				if !errors.Is(err, ErrVPPRead) {
					t.Fatalf("ListPolicies = %+v, %v, want ErrVPPRead", policies, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ListPolicies: %v", err)
			}
			if len(policies) != 1 {
				t.Fatalf("policies = %d, want 1", len(policies))
			}
			p := &policies[0]
			if got := selectorText(p.Src, p.SrcRange); got != tc.wantSrc {
				t.Errorf("src = %q, want %q", got, tc.wantSrc)
			}
			if got := selectorText(p.Dst, p.DstRange); got != tc.wantDst {
				t.Errorf("dst = %q, want %q", got, tc.wantDst)
			}
		})
	}
}

// TestVPPListPoliciesTakesFamilyFromRecord reads an entry for the IPv6 loopback
// on both sides, which the entry alone cannot tell from 0.0.0.1.
//
// VALIDATES: the entry Ze recorded decides, and two records that differ in the
// family alone decide nothing.
// PREVENTS: Ze listing its own entry as one it does not know.
func TestVPPListPoliciesTakesFamilyFromRecord(t *testing.T) {
	entryOf := func(text string) ipsec_types.IpsecSpdEntryV2 {
		entry := familyTestEntry(text, text, text, text)
		entry.LocalAddressStart = familyTestAddress(text)
		entry.LocalAddressStop = familyTestAddress(text)
		entry.RemoteAddressStart = familyTestAddress(text)
		entry.RemoteAddressStop = familyTestAddress(text)
		return ipsec_types.IpsecSpdEntryV2(entry)
	}
	cases := []struct {
		name     string
		recorded []string
		want     string
	}{
		{name: "recorded as IPv6", recorded: []string{"::1"}, want: "::1/128"},
		{name: "recorded as IPv4", recorded: []string{"0.0.0.1"}, want: "0.0.0.1/32"},
		{name: "recorded as both", recorded: []string{"::1", "0.0.0.1"}, want: "0.0.0.1/32 or ::1/128"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta := make(map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta)
			for _, text := range tc.recorded {
				meta[entryOf(text)] = vppSPDEntryMeta{role: PolicyRoleOperator}
			}
			b := &vppBackend{spdMeta: meta, ch: &readbackTestChannel{
				extraSPDs: map[uint32][]ipsec_types.IpsecSpdEntry{
					9: {familyTestEntry("::1", "::1", "::1", "::1")},
				},
			}}
			policies, err := b.ListPolicies()
			if err != nil {
				t.Fatalf("ListPolicies: %v", err)
			}
			if len(policies) != 1 {
				t.Fatalf("policies = %d, want 1", len(policies))
			}
			p := &policies[0]
			if got := selectorText(p.Src, p.SrcRange); got != tc.want {
				t.Errorf("src = %q, want %q", got, tc.want)
			}
			if p.Role != PolicyRoleOperator {
				t.Errorf("role = %v, want %v", p.Role, PolicyRoleOperator)
			}
		})
	}
}
