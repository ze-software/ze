// Design: docs/architecture/api/commands.md -- per-command declarations: value kinds of `| limit` keys
// Detail: register_route_value_kinds.go -- nearestAddressFamily, the Nearest of the address-family kind

package sysrib

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: the address-family kind the system RIB registers maps a refused
// family word to the registered family it most likely meant: a bare AFI name
// to its unicast family, an AFI and SAFI joined by `-` or `_` to the family
// joined by `/`, in any case; a word whose candidate the family registry does
// not hold, and a word past the length bound, map to nothing.
// PREVENTS: a Nearest that names a family the registry does not hold, or a
// list of family short forms kept beside the registry.
func TestAddressFamilyNearest(t *testing.T) {
	kind, registered := command.LookupValueKind(valueKindAddressFamily)
	require.True(t, registered)
	require.NotNil(t, kind.Nearest, "the address-family kind declares a Nearest")
	for value, want := range map[string]string{
		"ipv6":                  "ipv6/unicast",
		"IPv6":                  "ipv6/unicast",
		"ipv4":                  "ipv4/unicast",
		"ipv6-unicast":          "ipv6/unicast",
		"ipv4_multicast":        "ipv4/multicast",
		"IPV6-MULTICAST":        "ipv6/multicast",
		"nosuch":                "",
		"ipv6-nosuch":           "",
		"nosuch-unicast":        "",
		"ipv6/unicat":           "",
		"-unicast":              "",
		"ipv6-":                 "",
		strings.Repeat("a", 64): "",
	} {
		assert.Equal(t, want, kind.Nearest(value), "Nearest(%q)", value)
	}
}

// VALIDATES: spec-show-rib-7-ospf AC-3 at the dispatcher: `show rib | limit
// family ipv6` stays refused, and its fix names ipv6/unicast, the family the
// word means, as does `ipv6-unicast`; a word that means no registered family
// keeps the kind's example as its fix.
// PREVENTS: the fix of a refused family naming ipv4/unicast for a word that
// clearly meant an IPv6 family.
func TestShowRibFamilyRefusalFixesWithTheNearestFamily(t *testing.T) {
	registerSysRIBDeclarations(t)
	for input, want := range map[string]struct{ problem, fix string }{
		"show rib | limit family ipv6":         {"unknown address family ipv6", "show rib | limit family ipv6/unicast"},
		"show rib | limit family ipv6-unicast": {"unknown address family ipv6-unicast", "show rib | limit family ipv6/unicast"},
		"show rib | limit family nosuch":       {"unknown address family nosuch", "show rib | limit family ipv4/unicast"},
	} {
		_, err := command.CanonicalLine(input)
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "%q: want an operator refusal, got %v", input, err)
		assert.Equal(t, want.problem, refusal.Problem(), input)
		assert.Equal(t, want.fix, refusal.Fix(), input)
	}
}
