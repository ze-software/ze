// Detail: register_rib_value_kinds.go -- the kinds BGP's leftover-word redirect on show rib bgp names

package plugin

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// The bgp provider of show rib, its `| limit` keys and its leftover-word
	// redirect, whose kinds this package registers.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib"
	"github.com/ze-software/ze/internal/component/command"

	// show rib, opened to providers, its shared keys and its default selector
	// of IP forms and protocols, and the kinds they name, which the system RIB
	// registers.
	_ "github.com/ze-software/ze/internal/component/sysrib"
	"github.com/ze-software/ze/internal/core/opererr"
)

// The command the bgp provider answers for, the line that selects it by its
// one word, and the kind show rib's selector judges a prefix-text word by.
const (
	providerCommandShowRIB = "show rib"
	providerLineShowRIBBGP = "show rib bgp"
	providerFragmentKind   = "ip-prefix-fragment"
)

// showRIBResolver resolves show rib as the dispatcher does, with no leaf, so
// the word after it is judged by its default selector, which takes bgp as the
// protocol, and every word after that by the bgp provider's redirect.
func showRIBResolver(words []string) (command.CommandResolution, error) {
	if len(words) < 2 {
		return command.CommandResolution{}, nil
	}
	if !strings.EqualFold(strings.Join(words[:2], " "), providerCommandShowRIB) {
		return command.CommandResolution{}, nil
	}
	return command.CommandResolution{Path: providerCommandShowRIB, Consumed: 2, Known: true, HoldsArgDefs: true}, nil
}

// recordShowRIBPath records show rib as the dispatcher does when it registers
// it, so command.CanonicalLine knows it.
func recordShowRIBPath(t *testing.T) {
	t.Helper()
	require.NoError(t, command.RegisterCommandPath(providerCommandShowRIB))
}

// canonicalRefusal judges line as command.CanonicalLine does and answers the
// operator refusal it must get.
func canonicalRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	_, err := command.CanonicalLine(line)
	refusal, refused := errors.AsType[*opererr.Error](err)
	require.True(t, refused, "%q: want an operator refusal, got %v", line, err)
	return refusal
}

// TestBGPProviderLeftoverRedirect proves that a word typed after show rib bgp
// is refused with the `| limit` key the bgp provider's leftover-word redirect
// takes it as, read as the tail judgment reads it: the IP forms of show rib's
// selector first (an address, a prefix, the start of one, `10` included, so a
// word an IP form takes never gets the `| limit asn` fix), then BGP's order
// (an AS number, a family, a community, a mistyped IP form with no key, a
// peer); that the problem quotes the line and the why carries the sentence of
// the entry that names the key, and for a word an IP form refused, why the
// IP form refused it; that a word naming a view of the provider or of show
// rib runs no view and is fixed with the pipe form; that no redirect remains
// registered for show bgp rib; and that the IP prefix fragment kind carries
// no Belongs.
//
// VALIDATES: AC-6 of spec-show-rib-4-bgp-commands (D-2).
// PREVENTS: a refusal whose fix names a key that does not take the word, an IP
// form fixed as an AS number, a mistyped IP form read as a peer, a view taken
// from the second word after show rib, the operator guidance of a refused IP
// form lost, or the deleted show bgp rib keeping a redirect.
func TestBGPProviderLeftoverRedirect(t *testing.T) {
	_, found := command.LeftoverRedirectForCommand("show bgp rib")
	assert.False(t, found, "show bgp rib is deleted, so no redirect is registered for it")
	fragment, registered := command.LookupValueKind(providerFragmentKind)
	require.True(t, registered)
	assert.Nil(t, fragment.Belongs, "the fix comes from the redirect, never from the fragment kind")

	provider, provided := command.ProtocolProviderFor(providerCommandShowRIB, "bgp")
	require.True(t, provided, "bgp-cmd-rib registers the bgp provider of show rib")
	whyOf := make(map[string]string, len(provider.Redirect))
	for _, entry := range provider.Redirect {
		whyOf[entry.Key] = entry.Why
	}

	for _, tc := range []struct{ value, key, why string }{
		{"10.1.1.1", "longest-match", "longest prefix containing it"},
		{"10.0.0.0/24", "exact", "exactly that prefix"},
		{"10.", "prefix", "begins with it"},
		{"10", "prefix", "begins with it"},
		{"65000", "asn", "read as an AS number"},
		// Four digits with no colon begin no IPv4 prefix, and an IPv6 start is
		// taken only with its colon, so 2001 is an AS number.
		{"2001", "asn", "read as an AS number"},
		{"ipv4/unicast", "family", "| limit family"},
		{"65000:100", "community", "| limit community"},
		{"member-a", "peer", "read as a peer"},
		{"as65001", "peer", "read as a peer"},
		{"192.0.2.*", "peer", "read as a peer"},
		{"fe80", "peer", "read as a peer"},
		{"256.", "", ""},
		{"10.0.0.1/8", "", ""},
	} {
		line := providerLineShowRIBBGP + " " + tc.value
		_, err := command.ReadDispatchLineWith(line, showRIBResolver)
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "%q: want an operator refusal, got %v", line, err)
		assert.Contains(t, refusal.Problem(), line, "%q: the problem quotes the line", line)
		if tc.key == "" {
			assert.True(t, strings.HasPrefix(refusal.Fix(), providerLineShowRIBBGP+" | limit longest-match "),
				"%q: a mistyped IP form names no key, the fix shows the address form: %s", line, refusal.Fix())
			assert.NotContains(t, refusal.Fix(), tc.value, "%q: a word no key took is not copied into the fix", line)
			continue
		}
		assert.Equal(t, providerLineShowRIBBGP+" | limit "+tc.key+" "+tc.value, refusal.Fix(), "%q", line)
		assert.Contains(t, refusal.Why(), tc.why, "%q: a named key carries its sentence", line)
		require.NotEmpty(t, whyOf[tc.key], "%q: the redirect states a sentence for the key %s", line, tc.key)
		assert.Contains(t, refusal.Why(), whyOf[tc.key], "%q: the why is the sentence of the entry naming %s", line, tc.key)
	}

	// The why says why an IP form refused the word: an octet past 255, a mask
	// after a partial address, and an IPv6 start typed without its colon. If
	// one goes red, the guidance was lost in production: fix the code.
	for _, tc := range []struct{ value, why string }{
		{"256.", "IPv4 octets from 0 to 255"},
		{"10.0.0.1/8", "a mask only after a whole address"},
		{"fe80", "with at least one colon"},
	} {
		line := providerLineShowRIBBGP + " " + tc.value
		_, err := command.ReadDispatchLineWith(line, showRIBResolver)
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "%q: want an operator refusal, got %v", line, err)
		assert.Contains(t, refusal.Why(), tc.why, "%q: the why says why the IP form refused it", line)
	}

	for _, view := range []string{"received", "status", "best"} {
		line := providerLineShowRIBBGP + " " + view
		_, err := command.ReadDispatchLineWith(line, showRIBResolver)
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "%q: a view is never taken from the second word, got %v", line, err)
		assert.Equal(t, providerLineShowRIBBGP+" | "+view, refusal.Fix(), "%q: the one fix is the pipe form", line)
	}
}

// TestBGPProviderIPWordsFixedByShowRibSelectorOrder proves each IP form typed
// after show rib bgp, the eleven words show bgp rib took as its selector's
// value, is refused with the `| limit` key show rib's selector takes it as,
// in its order (an address, a prefix, the start of one) and in its canonical
// spelling; and that the explicit pipe forms on the line that selects BGP
// keep every key, an AS number canonical and one typed with `as` refused.
//
// VALIDATES: AC-6 of spec-show-rib-4-bgp-commands (D-2), the IP-only selector
// of the 2026-12-12 row of docs/architecture/api/commands.md on show rib bgp.
// PREVENTS: an IP form after show rib bgp fixed with another key or in a
// spelling other than the canonical one, or an explicit `| limit` key lost on
// the line that selects BGP.
func TestBGPProviderIPWordsFixedByShowRibSelectorOrder(t *testing.T) {
	recordShowRIBPath(t)

	for _, tc := range []struct{ word, key, canonical string }{
		{"10.1.1.1", "longest-match", "10.1.1.1"},
		{"2001:db8::1", "longest-match", "2001:db8::1"},
		{"10.0.0.0/8", "exact", "10.0.0.0/8"},
		{"192.0.2.0/24", "exact", "192.0.2.0/24"},
		{"2001:db8::/32", "exact", "2001:db8::/32"},
		{"10.0.", "prefix", "10.0."},
		{"10.0", "prefix", "10.0"},
		{"10", "prefix", "10"},
		{"10.0.0.0/2", "prefix", "10.0.0.0/2"},
		{"2001:db8:", "prefix", "2001:db8:"},
		{"FE80:", "prefix", "fe80:"},
	} {
		line := providerLineShowRIBBGP + " " + tc.word
		refusal := canonicalRefusal(t, line)
		assert.Contains(t, refusal.Problem(), line, "%q: the problem quotes the line", line)
		assert.Equal(t, providerLineShowRIBBGP+" | limit "+tc.key+" "+tc.canonical, refusal.Fix(), "%q", line)
	}

	for _, tc := range []struct{ line, canonical string }{
		{"show rib bgp | limit prefix foo", "show rib | limit protocol bgp | limit prefix foo"},
		{"show rib bgp | limit peer member-a", "show rib | limit protocol bgp | limit peer member-a"},
		{"show rib bgp | limit asn 65000", "show rib | limit protocol bgp | limit asn 65000"},
		{"show rib bgp | limit asn 1.10", "show rib | limit protocol bgp | limit asn 65546"},
	} {
		canonical, err := command.CanonicalLine(tc.line)
		require.NoError(t, err, "%q", tc.line)
		assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
	}
	refusal := canonicalRefusal(t, "show rib bgp | limit asn as65000")
	assert.Contains(t, refusal.Problem(), "| limit asn", "an AS number is typed without as")
}

// TestShowRIBBGPFormerSpellingsGetTheOrdinaryRefusal proves no word after
// show rib bgp is recognized as a former spelling of show bgp rib: each gets
// the refusal any word the command does not take gets, a view word typed
// inside a longer line the refusal of a pipe operation typed as an argument,
// fixed with its pipe form, and two words the generic refusal whose fix is
// the pipe form.
//
// VALIDATES: the 2026-12-13 row of docs/architecture/api/commands.md on
// former command spellings, on show rib bgp (spec-show-rib-4-bgp-commands
// AC-5, AC-6).
// PREVENTS: a former spelling of show bgp rib answered, or answered with a
// fix naming its replacement.
func TestShowRIBBGPFormerSpellingsGetTheOrdinaryRefusal(t *testing.T) {
	recordShowRIBPath(t)

	for _, line := range []string{
		"show rib bgp protocol",
		"show rib bgp protocol bgp",
		"show rib bgp protocol foo",
		"show rib bgp commands",
		"show rib bgp events",
		"show rib bgp help",
		"show rib bgp in",
		"show rib bgp IN",
		"show rib bgp in | count",
		"show rib bgp out",
		"show rib bgp out | count",
	} {
		refusal := canonicalRefusal(t, line)
		assert.Contains(t, refusal.Problem(), "does not take", "%q", line)
		// providerWordRefusal (a second word after the protocol) and
		// leftoverRefusal (more words) both name the command's path.
		assert.Contains(t, refusal.Problem(), "which show rib does not take", "%q", line)
	}

	// providerOperationRefusal names the word and the provider's line.
	refusal := canonicalRefusal(t, "show rib bgp best status")
	assert.Equal(t, "best is a pipe operation of show rib bgp, not an argument", refusal.Problem())
	assert.Equal(t, "show rib bgp | best | status", refusal.Fix())

	refusal = canonicalRefusal(t, "show rib bgp foo bar")
	assert.NotContains(t, refusal.Problem(), "is retired")
	assert.Contains(t, refusal.Fix(), "| limit", "the fix names the pipe form")
}
