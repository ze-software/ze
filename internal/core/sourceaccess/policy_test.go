// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: policy.go -- service list decisions

package sourceaccess

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/policygroup"
)

const (
	service   = "service dns-resolver"
	host      = "127.0.0.2"
	other     = "127.0.0.1"
	lan       = "127.0.0.0/8"
	v6        = "2001:db8::1"
	not19202  = "@not-192-0-2"
	outside   = "@outside"
	notV6Sub  = "@not-v6-sub"
	net19200  = "192.0.0.0/16"
	addr19201 = "192.0.1.1"
	addr19202 = "192.0.2.1"
	addr10    = "10.0.0.1"
	defaultV4 = "0.0.0.0/0"
	v6Net48   = "2001:db8:2::/48"
	v6In48    = "2001:db8:2:1::1"
	v6In64    = "2001:db8:2::1"
	v6Other   = "2001:db9::1"
)

func groups() policygroup.Lookup {
	return policygroup.FromSection(map[string]any{"address-group": map[string]any{
		"lan":         map[string]any{"cidr": []string{lan, "2001:db8::/32"}},
		"remote":      map[string]any{"cidr": "192.0.2.1"},
		"outside":     map[string]any{"cidr": "128.0.0.0/1", "invert": "yes"},
		"not-192-0-2": map[string]any{"cidr": "192.0.2.0/24", "invert": "yes"},
		"not-v6-sub":  map[string]any{"cidr": "2001:db8:2::/64", "invert": "yes"},
		"empty":       map[string]any{},
		"nobody":      map[string]any{"cidr": "none"},
		"whole":       map[string]any{"cidr": "0.0.0.0/0", "invert": "yes"},
	}})
}

func init() {
	if err := policygroup.RegisterSource("fixture-live", func(string, map[string]any) ([]netip.Prefix, error) {
		return []netip.Prefix{netip.MustParsePrefix(lan)}, nil
	}); err != nil {
		panic("BUG: sourceaccess test source: " + err.Error())
	}
}

// PREVENTS: accepting a group whose contents can change between commits.
func TestBuildOnlyUsesStaticSources(t *testing.T) {
	lookup := policygroup.FromSection(map[string]any{"address-group": map[string]any{
		"live": map[string]any{"fixture-live": "active"},
	}})
	p, err := Build(service, nil, []string{"@live", host}, lookup)
	if p != nil || err == nil || !strings.Contains(err.Error(), "fixture-live") {
		t.Fatalf("live group returned policy %v, error %v", p, err)
	}
}

// PREVENTS: failed or uninitialized policies being mistaken for unrestricted access.
func TestPolicyMissingFailsClosed(t *testing.T) {
	open := build(t, nil, nil)
	for _, p := range []*Policy{nil, {}, Compose(nil, open), Compose(open, new(Policy))} {
		check(t, p, false, host, v6)
	}
}

func build(t *testing.T, allow, deny []string, always ...netip.Prefix) *Policy {
	t.Helper()
	p, err := Build(service, allow, deny, groups(), always...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func check(t *testing.T, p *Policy, want bool, sources ...string) {
	t.Helper()
	for _, src := range sources {
		if got := p.Allows(netip.MustParseAddr(src)); got != want {
			t.Errorf("Allows(%s) = %t, want %t", src, got, want)
		}
	}
}

// VALIDATES: omitting both lists leaves clients alone and deny alone filters matches.
func TestPolicyAbsentAllowAdmitsEverybody(t *testing.T) {
	p := build(t, nil, nil)
	check(t, p, true, host, v6)
	if p.HasAllowedAddress() || !p.Allows(netip.Addr{}) {
		t.Fatal("an absent list supplies no address and requires no source")
	}
	p = build(t, nil, []string{host})
	check(t, p, true, other, v6)
	check(t, p, false, host)
}

// VALIDATES: every depth, both host exceptions and ties in either member order.
func TestPolicyLongestMatchAndDenyTies(t *testing.T) {
	for _, allow := range [][]string{
		{"@lan", "127.1.2.0/24", v6},
		{v6, "127.1.2.0/24", "@lan"},
	} {
		p := build(t, allow, []string{"127.1.0.0/16", host, "2001:db8::/64"})
		check(t, p, true, other, "127.1.2.0", "127.1.2.255", v6)
		check(t, p, false, host, "127.1.1.255", "127.1.3.0", "2001:db8::2")
	}
	check(t, build(t, []string{host, v6}, []string{host, v6}), false, host, v6)
	check(t, build(t, []string{host}, []string{lan}), true, host)
	check(t, build(t, []string{"@lan"}, []string{v6}), false, v6)
	p := build(t, []string{"@outside", host}, []string{lan})
	check(t, p, true, host, "10.0.0.1")
	check(t, p, false, other, "128.0.0.0", v6)
}

// VALIDATES: nobody and an empty complement both leave the allow list written.
func TestPolicyExplicitNobodyAllowAdmitsOnlyAlwaysAdmitted(t *testing.T) {
	for _, token := range []string{"none", "@nobody", "@whole"} {
		p := build(t, []string{token}, nil, netip.MustParsePrefix("127.0.0.1/32"))
		if p.HasAllowedAddress() {
			t.Errorf("%s unexpectedly supplied an address", token)
		}
		check(t, p, true, other)
		check(t, p, false, host, v6)
	}
}

// VALIDATES: a written deny matching nobody still requires a readable source.
func TestPolicyExplicitNobodyDenyDeniesNobody(t *testing.T) {
	for _, token := range []string{"none", "@nobody"} {
		p := build(t, nil, []string{token})
		check(t, p, true, host, v6)
		if p.Allows(netip.Addr{}) {
			t.Errorf("unreadable source passed with deny %s", token)
		}
	}
}

// VALIDATES: empty siblings contribute no addresses to either list.
func TestBuildEmptyGroupBesideMembersContributesNothing(t *testing.T) {
	p := build(t, []string{"@empty", "@nobody", lan}, []string{host, "@empty"})
	check(t, p, true, other)
	check(t, p, false, host, v6)
}

// VALIDATES: a dual-stack listener sees the IPv4 host policy.
func TestPolicyUnmapsIPv4Mapped(t *testing.T) {
	p := build(t, []string{lan}, []string{host})
	check(t, p, true, "::ffff:127.0.0.1")
	check(t, p, false, "::ffff:127.0.0.2")
}

// PREVENTS: a default route in one family admitting clients in the other.
func TestPolicyFamiliesNeverCross(t *testing.T) {
	check(t, build(t, []string{"::/0"}, nil), false, host, "::ffff:127.0.0.1")
	check(t, build(t, []string{"0.0.0.0/0"}, nil), false, v6)
}

// VALIDATES: literals and two named groups contribute their union.
func TestBuildMixedMembersAndGroups(t *testing.T) {
	p := build(t, []string{"@lan", "@remote", "198.51.100.1"}, nil)
	if !p.HasAllowedAddress() {
		t.Fatal("missing allowed address")
	}
	check(t, p, true, host, v6, "192.0.2.1", "198.51.100.1")
	check(t, p, false, "192.0.2.2")
}

// PREVENTS: a partial policy escaping after either list fails resolution.
func TestBuildRefusesInvalidLists(t *testing.T) {
	for _, members := range [][]string{{}, {"@empty"}, {host, "@missing"}, {"none", host}} {
		for _, allow := range []bool{true, false} {
			a, d, leaf := members, []string{other}, " allow-from"
			if !allow {
				a, d, leaf = d, a, " deny-from"
			}
			p, err := Build(service, a, d, groups())
			if p != nil || err == nil || !strings.Contains(err.Error(), service+leaf) {
				t.Errorf("%s %v: policy %v, error %v", leaf, members, p, err)
			}
		}
	}
}

// VALIDATES: the configured exception beats even a more specific deny.
func TestAlwaysAdmittedBeatsDeny(t *testing.T) {
	p := build(t, nil, []string{host, v6}, netip.MustParsePrefix(lan))
	check(t, p, true, host)
	check(t, p, false, v6)
}

// PREVENTS: silently widening an exception by clearing a host's low bits.
func TestBuildRefusesInvalidExceptions(t *testing.T) {
	for _, prefix := range []netip.Prefix{{}, netip.MustParsePrefix("127.0.0.1/8")} {
		p, err := Build(service, []string{"none"}, nil, groups(), prefix)
		if p != nil || err == nil || !strings.Contains(err.Error(), "invalid service exception") {
			t.Errorf("exception %v returned %v, %v", prefix, p, err)
		}
	}
}

// VALIDATES: a reload admits only clients passing each complete policy independently.
func TestComposeIsIntersection(t *testing.T) {
	a := build(t, []string{lan}, []string{host})
	b := build(t, []string{host, other, v6}, nil)
	for _, p := range []*Policy{Compose(a, b), Compose(b, a)} {
		check(t, p, true, other)
		check(t, p, false, host, "127.0.0.3", v6)
	}
	check(t, a, true, "127.0.0.3")
	check(t, b, true, v6)
}

// VALIDATES: even a reload intersection with inverted groups allocates nothing per client.
func TestLookupAllocatesNothing(t *testing.T) {
	p := Compose(build(t, []string{"@lan"}, []string{other}), build(t, nil, []string{v6}))
	src := netip.MustParseAddr(host)
	if got := testing.AllocsPerRun(1000, func() {
		if !p.Allows(src) {
			t.Fatal("host refused")
		}
	}); got != 0 {
		t.Fatalf("allocations per lookup = %v", got)
	}
	inv := Compose(
		build(t, []string{not19202}, []string{net19200}),
		build(t, []string{defaultV4}, []string{outside}),
	)
	admittedSrc := netip.MustParseAddr("198.51.100.1")
	explicitDenySrc := netip.MustParseAddr(addr19201)
	invertedDenySrc := netip.MustParseAddr(addr10)
	if got := testing.AllocsPerRun(1000, func() {
		if !inv.Allows(admittedSrc) {
			t.Fatal("inverted allow refused")
		}
		if inv.Allows(explicitDenySrc) {
			t.Fatal("explicit deny admitted")
		}
		if inv.Allows(invertedDenySrc) {
			t.Fatal("inverted deny admitted")
		}
	}); got != 0 {
		t.Fatalf("allocations per inverted lookup = %v", got)
	}
}

// PREVENTS: synthetic complement chunks from an inverted allow group overriding an explicit deny.
func TestPolicyInvertedAllowBeatenByExplicitDeny(t *testing.T) {
	p := build(t, []string{not19202}, []string{net19200})
	check(t, p, false, addr19201, addr19202)
	check(t, p, true, addr10)
	var c Counters
	if c.Admit(p, netip.MustParseAddr(addr19201)) || c.Denied() != 1 || c.NotAllowed() != 0 {
		t.Fatalf("explicit deny over inverted allow: denied=%d notAllowed=%d", c.Denied(), c.NotAllowed())
	}
}

// PREVENTS: synthetic complement chunks from an inverted deny group overriding an explicit allow.
func TestPolicyInvertedDenyBeatenByExplicitAllow(t *testing.T) {
	p := build(t, []string{net19200}, []string{not19202})
	check(t, p, true, addr19201, addr19202)
	check(t, p, false, addr10)
	var c Counters
	if c.Admit(p, netip.MustParseAddr(addr10)) || c.Denied() != 1 || c.NotAllowed() != 0 {
		t.Fatalf("inverted deny refusal: denied=%d notAllowed=%d", c.Denied(), c.NotAllowed())
	}
}

// VALIDATES: inverted groups tie at /0 with each other and with literal default routes, and deny wins.
func TestPolicyInvertedAndDefaultTiesDenied(t *testing.T) {
	p := build(t, []string{not19202}, []string{outside})
	check(t, p, false, addr10, addr19202)
	check(t, p, true, "198.51.100.1")

	p = build(t, []string{not19202}, []string{not19202})
	check(t, p, false, addr10, addr19202)

	p = build(t, []string{defaultV4}, []string{not19202})
	check(t, p, false, addr10)
	check(t, p, true, addr19202)
	var c Counters
	if c.Admit(p, netip.MustParseAddr(addr10)) || c.Denied() != 1 || c.NotAllowed() != 0 {
		t.Fatalf("default allow vs inverted deny tie: denied=%d notAllowed=%d", c.Denied(), c.NotAllowed())
	}

	p = build(t, []string{not19202}, []string{defaultV4})
	check(t, p, false, addr10, addr19202)
}

// VALIDATES: IPv6 inverted groups lose to explicit IPv6 prefixes and never cross address families.
func TestPolicyInvertedIPv6AndFamilyIsolation(t *testing.T) {
	p := build(t, []string{notV6Sub}, []string{v6Net48})
	check(t, p, false, v6In48, v6In64, addr10)
	check(t, p, true, v6Other)

	p = build(t, []string{v6Net48}, []string{notV6Sub})
	check(t, p, true, v6In48, v6In64)
	check(t, p, false, v6Other, addr10)

	p = build(t, []string{not19202}, nil)
	check(t, p, false, v6)
	check(t, p, true, addr10)

	p = build(t, nil, []string{not19202})
	check(t, p, true, v6, addr19202)
	check(t, p, false, addr10)
}

// VALIDATES: a non-empty inverted allow supplies an address while an empty complement does not.
func TestPolicyHasAllowedAddressWithInvertedGroup(t *testing.T) {
	if !build(t, []string{outside}, nil).HasAllowedAddress() {
		t.Fatal("@outside did not report an allowed address")
	}
	if !build(t, []string{not19202}, nil).HasAllowedAddress() {
		t.Fatal("@not-192-0-2 did not report an allowed address")
	}
	if build(t, []string{"@whole"}, nil).HasAllowedAddress() {
		t.Fatal("@whole unexpectedly reported an allowed address")
	}
}

// VALIDATES: a single refusal increments only its reason, even during reload.
func TestRefusalCountedByReason(t *testing.T) {
	var c Counters
	p := Compose(build(t, []string{lan}, nil), build(t, nil, []string{host}))
	if !c.Admit(p, netip.MustParseAddr(other)) || c.Denied() != 0 || c.NotAllowed() != 0 {
		t.Fatal("allowed source counted as refused")
	}
	if c.Admit(p, netip.MustParseAddr(host)) || c.Denied() != 1 || c.NotAllowed() != 0 {
		t.Fatal("deny not counted separately")
	}
	if c.Admit(p, netip.MustParseAddr(v6)) || c.Denied() != 1 || c.NotAllowed() != 1 {
		t.Fatal("allow miss not counted separately")
	}
}

// A delivery must never turn an invalid or empty deny list into no restriction.
func TestDeliveredMembers(t *testing.T) {
	if Members(nil, "deny-from") != nil {
		t.Fatal("absent list read as present")
	}
	for _, raw := range []any{nil, "", []string{}, []any{}, []any{host, 5}, 42} {
		deny := Members(map[string]any{"deny-from": raw}, "deny-from")
		if _, err := Build(service, nil, deny, groups()); err == nil {
			t.Errorf("accepted malformed deny-from %#v", raw)
		}
	}
	for _, raw := range []any{host, []string{host}, []any{host}} {
		deny := Members(map[string]any{"deny-from": raw}, "deny-from")
		p := build(t, nil, deny)
		check(t, p, false, host)
		check(t, p, true, other)
	}
}
