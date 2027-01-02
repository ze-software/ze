// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: typed.go -- typed policy group validation and resolution

package policygroup

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: Port entry boundary values (1..65535), ordered ranges, and strict syntax.
// PREVENTS: Port 0, >65535, reversed ranges, whitespace, or comma lists entering a port-group.
func TestParsePortEntryBoundaries(t *testing.T) {
	valid := []struct {
		in   string
		want PortRange
	}{
		{"1", PortRange{Lo: 1, Hi: 1}},
		{"80", PortRange{Lo: 80, Hi: 80}},
		{"65535", PortRange{Lo: 65535, Hi: 65535}},
		{"80-80", PortRange{Lo: 80, Hi: 80}},
		{"8080-8090", PortRange{Lo: 8080, Hi: 8090}},
		{"1-65535", PortRange{Lo: 1, Hi: 65535}},
	}
	for _, tc := range valid {
		got, err := ParsePortEntry("policy port-group web port", tc.in)
		if err != nil {
			t.Fatalf("ParsePortEntry(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParsePortEntry(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}

	invalid := []struct {
		in   string
		want string
	}{
		{"", "not a valid port"},
		{"0", "Port 0"},
		{"65536", "1 and 65535"},
		{"0-80", "Port 0"},
		{"80-65536", "1 and 65535"},
		{"90-80", "reversed"},
		{"80,443", "comma-separated"},
		{" 80", "not a valid port"},
		{"80 ", "not a valid port"},
		{"80 - 90", "not a valid port"},
		{"80-90-100", "not a valid port"},
		{"0x50", "not a valid port"},
		{"-1", "not a valid port"},
		{"none", "not a valid port"},
	}
	for _, tc := range invalid {
		got, err := ParsePortEntry("policy port-group web port", tc.in)
		if err == nil {
			t.Fatalf("ParsePortEntry(%q) succeeded with %+v, want error containing %q", tc.in, got, tc.want)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("ParsePortEntry(%q) error %q missing %q", tc.in, err.Error(), tc.want)
		}
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Errorf("ParsePortEntry(%q) returned %T, want *opererr.Error", tc.in, err)
		}
	}
}

// VALIDATES: Literal scalar port match accepts comma lists up to 128 disjoint non-adjacent entries.
// PREVENTS: Accepting overlaps, adjacent ranges, >128 entries, or empty comma items.
func TestParsePortMatchLiteral(t *testing.T) {
	got, err := ParsePortMatchLiteral("when destination-port", "443,80,8080-8090,65535")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []PortRange{
		{Lo: 80, Hi: 80},
		{Lo: 443, Hi: 443},
		{Lo: 8080, Hi: 8090},
		{Lo: 65535, Hi: 65535},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// Exactly 128 disjoint, non-adjacent entries succeed.
	parts := make([]string, MaxPortMatchEntries)
	for i := range parts {
		parts[i] = strconv.Itoa(i*2 + 1)
	}
	if _, err := ParsePortMatchLiteral("when destination-port", strings.Join(parts, ",")); err != nil {
		t.Fatalf("128 entries failed: %v", err)
	}
	// 129 entries fail and direct operator to policy port-group.
	parts = append(parts, strconv.Itoa(MaxPortMatchEntries*2+1))
	if _, err := ParsePortMatchLiteral("when destination-port", strings.Join(parts, ",")); err == nil ||
		!strings.Contains(err.Error(), "more than") || !strings.Contains(err.Error(), "policy port-group") {
		t.Fatalf("129 entries: want cap error naming policy port-group, got %v", err)
	}

	bad := []struct {
		in   string
		want string
	}{
		{"", "empty"},
		{"80,", "empty entry"},
		{",80", "empty entry"},
		{"80,,443", "empty entry"},
		{"1-10,5-15", "overlaps"},
		{"22,22", "overlaps"},
		{"1-10,11-20", "adjacent"},
		{"65534,65535", "adjacent"},
		{"90-80", "reversed"},
		{"0", "Port 0"},
		{"65536", "1 and 65535"},
		{"none", "not a valid port"},
	}
	for _, tc := range bad {
		if _, err := ParsePortMatchLiteral("when destination-port", tc.in); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("ParsePortMatchLiteral(%q) = %v, want substring %q", tc.in, err, tc.want)
		}
	}
}

// VALIDATES: CoalescePortRanges sorts and merges overlapping and adjacent ranges including 65535.
// PREVENTS: Duplicate or adjacent port-group intervals reaching nftables or overflowing uint16 at 65535.
func TestCoalescePortRanges(t *testing.T) {
	if got := CoalescePortRanges(nil); got != nil {
		t.Fatalf("CoalescePortRanges(nil) = %v, want nil", got)
	}
	input := []PortRange{
		{Lo: 65535, Hi: 65535},
		{Lo: 8080, Hi: 8090},
		{Lo: 81, Hi: 81},
		{Lo: 80, Hi: 80},
		{Lo: 8085, Hi: 8095},
		{Lo: 8082, Hi: 8084},
		{Lo: 65534, Hi: 65535},
	}
	snapshot := slices.Clone(input)
	got := CoalescePortRanges(input)
	if !slices.Equal(input, snapshot) {
		t.Fatalf("CoalescePortRanges mutated caller input")
	}
	want := []PortRange{
		{Lo: 80, Hi: 81},
		{Lo: 8080, Hi: 8095},
		{Lo: 65534, Hi: 65535},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("CoalescePortRanges = %+v, want %+v", got, want)
	}
}

// VALIDATES: Exact interface name boundaries in groups vs trailing '*' wildcard on literal match leaves.
// PREVENTS: Allowing '*' in policy interface-group or rejecting valid trailing '*' on a match leaf.
func TestCheckInterfaceBoundaries(t *testing.T) {
	maxName := strings.Repeat("a", MaxInterfaceNameLen)
	tooLong := strings.Repeat("a", MaxInterfaceNameLen+1)

	for _, okName := range []string{"a", "eth0", "none", maxName} {
		if err := CheckInterfaceEntry("policy interface-group uplinks interface", okName); err != nil {
			t.Fatalf("CheckInterfaceEntry(%q) unexpected error: %v", okName, err)
		}
		if err := CheckInterfaceMatchLiteral("when input-interface", okName); err != nil {
			t.Fatalf("CheckInterfaceMatchLiteral(%q) unexpected error: %v", okName, err)
		}
	}

	for _, badGroup := range []struct {
		in   string
		want string
	}{
		{"", "empty"},
		{tooLong, "15-byte"},
		{"eth\x000", "NUL"},
		{"eth*", "'*'"},
		{"*", "'*'"},
		{"e*0", "'*'"},
	} {
		if err := CheckInterfaceEntry("policy interface-group uplinks interface", badGroup.in); err == nil || !strings.Contains(err.Error(), badGroup.want) {
			t.Errorf("CheckInterfaceEntry(%q) = %v, want %q", badGroup.in, err, badGroup.want)
		}
	}

	for _, okWild := range []string{"eth*", maxName + "*"} {
		if err := CheckInterfaceMatchLiteral("when input-interface", okWild); err != nil {
			t.Fatalf("CheckInterfaceMatchLiteral(%q) unexpected error: %v", okWild, err)
		}
	}
	for _, badMatch := range []struct {
		in   string
		want string
	}{
		{"", "empty"},
		{"*", "no interface prefix"},
		{tooLong, "15-byte"},
		{tooLong + "*", "15-byte"},
		{"eth\x00*", "NUL"},
		{"e*th0", "before the end"},
		{"eth**", "before the end"},
	} {
		if err := CheckInterfaceMatchLiteral("when input-interface", badMatch.in); err == nil || !strings.Contains(err.Error(), badMatch.want) {
			t.Errorf("CheckInterfaceMatchLiteral(%q) = %v, want %q", badMatch.in, err, badMatch.want)
		}
	}
}

// VALIDATES: Unsigned 32-bit mark boundaries in decimal and 0x/0X hex without masks or overflow.
// PREVENTS: Negative values, 33-bit truncation, masks, or Go underscore separators entering mark-group.
func TestParseMarkEntryBoundaries(t *testing.T) {
	valid := []struct {
		in   string
		want uint32
	}{
		{"0", 0},
		{"17", 17},
		{"4294967295", 0xffffffff},
		{"0x0", 0},
		{"0x10", 16},
		{"0X1a", 26},
		{"0xffffffff", 0xffffffff},
		{"0XFFFFFFFF", 0xffffffff},
	}
	for _, tc := range valid {
		got, err := ParseMarkEntry("policy mark-group vpn mark", tc.in)
		if err != nil {
			t.Fatalf("ParseMarkEntry(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseMarkEntry(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}

	invalid := []string{"", "-1", "+1", "4294967296", "0x100000000", "0x10/0xff", "16/255", "0x", "0x1_0", " 10", "none", "0xgg"}
	for _, in := range invalid {
		if got, err := ParseMarkEntry("policy mark-group vpn mark", in); err == nil {
			t.Errorf("ParseMarkEntry(%q) succeeded with %d, want error", in, got)
		}
	}
}

// VALIDATES: Strict six-octet colon-separated hexadecimal MAC address parsing.
// PREVENTS: 5-byte, 7-byte, dash-separated, single-digit octet, or non-hex values entering mac-group.
func TestParseMACEntryBoundaries(t *testing.T) {
	valid := []struct {
		in   string
		want [6]byte
	}{
		{"00:00:00:00:00:00", [6]byte{0, 0, 0, 0, 0, 0}},
		{"ff:ff:ff:ff:ff:ff", [6]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}},
		{"AA:BB:CC:DD:EE:FF", [6]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}},
		{"aA:01:23:45:67:89", [6]byte{0xaa, 0x01, 0x23, 0x45, 0x67, 0x89}},
	}
	for _, tc := range valid {
		got, err := ParseMACEntry("policy mac-group printers mac", tc.in)
		if err != nil {
			t.Fatalf("ParseMACEntry(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseMACEntry(%q) = %x, want %x", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"aa:bb:cc:dd:ee",
		"aa:bb:cc:dd:ee:ff:00",
		"aa-bb-cc-dd-ee-ff",
		"a:bb:cc:dd:ee:ff",
		"aa:bb:cc:dd:ee:f",
		"gg:bb:cc:dd:ee:ff",
		"aabb.ccdd.eeff",
		" aa:bb:cc:dd:ee:ff",
		"none",
	}
	for _, in := range invalid {
		if got, err := ParseMACEntry("policy mac-group printers mac", in); err == nil {
			t.Errorf("ParseMACEntry(%q) succeeded with %x, want error", in, got)
		}
	}
}

// VALIDATES: Typed group resolution over Lookup handles literals, groups, empty groups, wrong kinds, and missing delivery.
// PREVENTS: Cross-kind lookup confusion or treating missing policy delivery as an unknown group.
func TestResolveTypedGroups(t *testing.T) {
	lookup := FromSection(map[string]any{
		KindAddress: map[string]any{
			"web": map[string]any{"cidr": []string{"192.0.2.1/32"}},
		},
		KindPort: map[string]any{
			"http":  map[string]any{"port": []string{"443", "80", "81", "8080-8090", "8085-8095"}},
			"empty": map[string]any{},
		},
		KindInterface: map[string]any{
			"uplinks": map[string]any{"interface": []string{"eth0", "eth1", "eth0"}},
			"empty":   map[string]any{"interface": []string{}},
		},
		KindMark: map[string]any{
			"vpn":   map[string]any{"mark": []string{"0x10", "17", "16"}},
			"empty": map[string]any{},
		},
		KindMAC: map[string]any{
			"printers": map[string]any{"mac": []string{"AA:BB:CC:DD:EE:FF", "aa:bb:cc:dd:ee:ff", "00:11:22:33:44:55"}},
			"empty":    map[string]any{},
		},
	})

	// Port literal and port group resolution.
	litPort, err := ResolvePort("when destination-port", "443,80", lookup)
	if err != nil || litPort.IsGroup() || !slices.Equal(litPort.Ranges, []PortRange{{Lo: 80, Hi: 80}, {Lo: 443, Hi: 443}}) {
		t.Fatalf("ResolvePort literal = %+v, %v", litPort, err)
	}
	grpPort, err := ResolvePort("when destination-port", "@http", lookup)
	if err != nil || !grpPort.IsGroup() || grpPort.Group != "http" ||
		!slices.Equal(grpPort.Ranges, []PortRange{{Lo: 80, Hi: 81}, {Lo: 443, Hi: 443}, {Lo: 8080, Hi: 8095}}) {
		t.Fatalf("ResolvePort group = %+v, %v", grpPort, err)
	}

	// Wrong kind notes the defined kind and offers the creation command.
	_, err = ResolvePort("when destination-port", "@web", lookup)
	if err == nil || !strings.Contains(err.Error(), "no port group web is defined") ||
		!strings.Contains(err.Error(), "web is defined as an address-group, not a port-group") ||
		!strings.Contains(err.Error(), "set policy port-group web port <port>, or delete when destination-port @web") {
		t.Fatalf("ResolvePort wrong kind = %v", err)
	}

	// Interface literal, wildcard, and group resolution.
	litIface, err := ResolveInterface("when input-interface", "l2tp*", lookup)
	if err != nil || litIface.IsGroup() || litIface.Name != "l2tp" || !litIface.Wildcard {
		t.Fatalf("ResolveInterface wildcard = %+v, %v", litIface, err)
	}
	grpIface, err := ResolveInterface("when input-interface", "@uplinks", lookup)
	if err != nil || !grpIface.IsGroup() || grpIface.Group != "uplinks" || !slices.Equal(grpIface.Names, []string{"eth0", "eth1"}) {
		t.Fatalf("ResolveInterface group = %+v, %v", grpIface, err)
	}

	// Mark and MAC group resolution.
	marks, err := ResolveMarkGroup("when mark", "vpn", lookup)
	if err != nil || !slices.Equal(marks, []uint32{16, 17}) {
		t.Fatalf("ResolveMarkGroup = %v, %v", marks, err)
	}
	macs, err := ResolveMACGroup("when mac", "printers", lookup)
	wantMACs := [][6]byte{{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}, {0x00, 0x11, 0x22, 0x33, 0x44, 0x55}}
	if err != nil || !slices.Equal(macs, wantMACs) {
		t.Fatalf("ResolveMACGroup = %x, %v", macs, err)
	}

	// Empty typed groups are valid definitions, but referencing them fails.
	for _, kind := range []string{KindPort, KindInterface, KindMark, KindMAC} {
		members, err := ValidateTypedGroup(kind, "empty", map[string]any{})
		if err != nil || len(members) != 0 {
			t.Fatalf("ValidateTypedGroup(%s, empty) = %v, %v", kind, members, err)
		}
	}
	if _, err := ResolvePort("when destination-port", "@empty", lookup); err == nil || !strings.Contains(err.Error(), "empty port group @empty") {
		t.Fatalf("ResolvePort empty = %v", err)
	}
	if _, err := ResolveInterface("when input-interface", "@empty", lookup); err == nil || !strings.Contains(err.Error(), "empty interface group @empty") {
		t.Fatalf("ResolveInterface empty = %v", err)
	}
	if _, err := ResolveMarkGroup("when mark", "empty", lookup); err == nil || !strings.Contains(err.Error(), "empty mark group @empty") {
		t.Fatalf("ResolveMarkGroup empty = %v", err)
	}
	if _, err := ResolveMACGroup("when mac", "empty", lookup); err == nil || !strings.Contains(err.Error(), "empty mac group @empty") {
		t.Fatalf("ResolveMACGroup empty = %v", err)
	}

	// Missing delivery is distinct from an unknown group.
	undelivered := FromSection(nil)
	if _, err := ResolvePort("when destination-port", "@http", undelivered); err == nil || !strings.Contains(err.Error(), "policy section was not delivered") {
		t.Fatalf("ResolvePort undelivered = %v", err)
	}
	if _, err := ResolveInterface("when input-interface", "@uplinks", undelivered); err == nil || !strings.Contains(err.Error(), "policy section was not delivered") {
		t.Fatalf("ResolveInterface undelivered = %v", err)
	}
	if _, err := ResolveMarkGroup("when mark", "vpn", undelivered); err == nil || !strings.Contains(err.Error(), "policy section was not delivered") {
		t.Fatalf("ResolveMarkGroup undelivered = %v", err)
	}
	if _, err := ResolveMACGroup("when mac", "printers", undelivered); err == nil || !strings.Contains(err.Error(), "policy section was not delivered") {
		t.Fatalf("ResolveMACGroup undelivered = %v", err)
	}
}

// TestInterfaceNameRefusalsNameNoSystemDevice proves that a refused interface name is explained
// with names of the configuration.
//
// PREVENTS: an error that asks for a Linux interface name, or that offers eth0. Ze takes the
// names that the operator gives the interfaces.
func TestInterfaceNameRefusalsNameNoSystemDevice(t *testing.T) {
	for _, bad := range []string{"", "*", "up\x00link", "up*link", "a-name-of-more-than-15"} {
		for what, err := range map[string]error{
			"group member": CheckInterfaceEntry("policy interface-group uplinks interface", bad),
			"match":        CheckInterfaceMatchLiteral("when input-interface", bad),
		} {
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("%s %q: %v is no refusal with a fix", what, bad, err)
			}
			for _, name := range []string{"eth", "Linux interface name"} {
				if strings.Contains(refusal.Why()+refusal.Fix(), name) {
					t.Errorf("%s %q: why %q, fix %q: both must not say %q", what, bad, refusal.Why(), refusal.Fix(), name)
				}
			}
		}
	}
}
