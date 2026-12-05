// Design: docs/architecture/config/yang-config-design.md — config editor
// Related: validator_candidate_keys.go -- candidateKeys, candidatePath

package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// repeatedPeerMissingRemoteASN holds peer edge deactivated, complete, and then
// active with no remote ASN, so the candidate stores the active peer under
// "edge#1" and its `peer edge {` is line 14.
const repeatedPeerMissingRemoteASN = `bgp {
  inactive: peer edge {
    connection {
      remote {
        ip 192.0.2.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
  }
  peer edge {
    connection {
      remote {
        ip 192.0.2.1
      }
    }
  }
}`

// lonePeerMissingRemoteASN is the active peer of repeatedPeerMissingRemoteASN
// alone, whose `peer edge {` is line 2.
const lonePeerMissingRemoteASN = `bgp {
  peer edge {
    connection {
      remote {
        ip 192.0.2.1
      }
    }
  }
}`

// remoteASNFixes answers the warnings whose fix sets a peer's remote ASN.
func remoteASNFixes(warnings []ConfigValidationError) []ConfigValidationError {
	var fixes []ConfigValidationError
	for _, warning := range warnings {
		if warning.Fix == nil {
			continue
		}
		args := warning.Fix.Args
		if len(args) < 4 {
			continue
		}
		if !slices.Equal(args[len(args)-4:len(args)-1], []string{"session", "asn", "remote"}) {
			continue
		}
		fixes = append(fixes, warning)
	}
	return fixes
}

// TestEditorPeerFixAddressesTheActiveTwin proves a peer warning's fix reaches
// the active peer written after a deactivated twin of the same name, and its
// line lands on that peer. Method: Validate over a deactivated complete peer
// edge beside an active one lacking its remote ASN, and, as the control that
// a lone peer keeps its own key and line, over the active peer alone.
//
// VALIDATES: validateWithYANG names the peer by the storage key the candidate
// holds it under (candidateKeys, recorded before PruneInactive re-keys the
// active peer to "edge"), and findPeerLine finds the second `peer edge` line.
// PREVENTS: `fix: set bgp peer edge session asn remote <value>`, which a typed
// path delivers to the deactivated twin, leaving the active peer without its
// ASN; and the warning's line landing on `inactive: peer edge {`.
// Break: record the keys after PruneInactive in activeTree; the active peer is
// then recorded under "edge" and the first assertions go red. Counting no
// repeat in findPeerLine turns the line assertion red.
func TestEditorPeerFixAddressesTheActiveTwin(t *testing.T) {
	v, err := NewConfigValidator()
	require.NoError(t, err)

	fixes := remoteASNFixes(v.Validate(repeatedPeerMissingRemoteASN).Warnings)
	require.NotEmpty(t, fixes, "the active peer lacks its remote ASN")
	for _, fix := range fixes {
		assert.Equal(t, []string{"bgp", "peer", "edge#1"}, fix.Fix.Args[:3], "the fix must reach the active peer, stored as edge#1")
		assert.Equal(t, 14, fix.Line, "the warning must land on the active peer's line")
		assert.True(t, strings.HasPrefix(fix.Message, "peer edge#1: "), "the message names the peer as the fix does: %q", fix.Message)
	}

	lone := remoteASNFixes(v.Validate(lonePeerMissingRemoteASN).Warnings)
	require.NotEmpty(t, lone, "a lone peer lacking its remote ASN is warned about")
	for _, fix := range lone {
		assert.Equal(t, []string{"bgp", "peer", "edge"}, fix.Fix.Args[:3])
		assert.Equal(t, 2, fix.Line)
	}
}

// TestEditorSectionFixAddressesTheActiveTwin proves a section walk refusal of
// an entry written after a deactivated twin carries a fix that reaches that
// entry. Method: an OSPF interface eth0 deactivated and then active, the
// active one's cost set out of range in the candidate, through sectionErrors
// over the active configuration activeTree answers.
//
// VALIDATES: candidateRefusal rewrites the refusal's path to the key the
// candidate stores the active interface under.
// PREVENTS: `fix: set ospf interfaces interface eth0 cost ...`, which sets the
// deactivated twin.
// Break: hand the refusal to refusalIssue unchanged in sectionErrors; the fix
// then names eth0 and goes red.
func TestEditorSectionFixAddressesTheActiveTwin(t *testing.T) {
	v, err := NewConfigValidator()
	require.NoError(t, err)
	tree, err := config.NewParser(v.schema).Parse("ospf { interfaces { inactive: interface eth0 { cost 10; } interface eth0 { cost 10; } } }")
	require.NoError(t, err)
	interfaces := tree.GetContainer("ospf").GetContainer("interfaces").GetList("interface")
	require.Contains(t, interfaces, "eth0#1", "the active interface is stored under the generated key")
	interfaces["eth0#1"].Set("cost", "0")

	var matched bool
	for _, issue := range v.sectionErrors(v.activeTree(tree)) {
		if !strings.Contains(issue.Message, "is outside the accepted range") {
			continue
		}
		matched = true
		require.NotNil(t, issue.Fix)
		require.GreaterOrEqual(t, len(issue.Fix.Args), 4)
		assert.Equal(t, []string{"ospf", "interfaces", "interface", "eth0#1"}, issue.Fix.Args[:4])
	}
	assert.True(t, matched, "the section walk refused the active interface's cost")
}

// TestEditorRequiredFixAddressesTheActiveTwin proves the generic ze:required
// warning of an entry written after a deactivated twin names that entry.
// Method: the required-hint probe module, a deactivated complete target one
// beside an active one lacking its address, through validateCore.
//
// VALIDATES: validateWithYANG rewrites the CheckRequired path through
// candidatePath, so the fix addresses the entry by its storage key, and the
// message names the entry by the key the operator wrote.
// PREVENTS: `set required-probe target one address <value>`, which sets the
// deactivated twin, and a message naming `one#1`, a key no operator wrote.
// Break: use rv.Path unchanged for the fix; it then names one and goes red.
// Break: name the entry by entry.key in the message; it then reads one#1.
func TestEditorRequiredFixAddressesTheActiveTwin(t *testing.T) {
	t.Cleanup(yangtest.UseModule(t, "ze-required-hint-probe-conf.yang", requiredHintProbe))
	v, err := NewConfigValidator()
	require.NoError(t, err)

	result, _, parseErr := v.validateCore("required-probe { inactive: target one { address ready; } target one { } }")
	require.NoError(t, parseErr)
	var matched bool
	for _, warning := range result.Warnings {
		if warning.Fix == nil {
			continue
		}
		if !strings.Contains(warning.Message, `missing required field "address"`) {
			continue
		}
		matched = true
		assert.Equal(t, []string{"required-probe", "target", "one#1", "address", "<value>"}, warning.Fix.Args)
		assert.Contains(t, warning.Message, `required-probe/target one: missing required field "address"`,
			"the message names the entry by the key as written")
		assert.NotContains(t, warning.Message, "one#1:", "the message names a key no operator wrote")
	}
	assert.True(t, matched, "the active target lacks its address: %v", result.Warnings)
}

// TestCandidatePathNestedRepeats proves the rewriting of a path through two
// nested entries, each written after a deactivated twin. Method: the
// reference probe module, site eu/a deactivated and then active, the active
// site holding slot s5 deactivated and then active, through activeTree and
// candidatePath.
//
// VALIDATES: each level is addressed by its own storage key ("eu name a#1",
// "s5#1"), the deepest entry is answered, and the active configuration holds
// both under the keys as written.
// PREVENTS: a fix addressing the inner entry inside the outer twin, or the
// inner twin inside the right outer entry.
// Break: stop candidatePath after its first list step; the slot key then
// stays s5 and goes red.
func TestCandidatePathNestedRepeats(t *testing.T) {
	schema, err := config.SchemaOf(referenceCompleter(t).schema)
	require.NoError(t, err)
	v := &ConfigValidator{schema: schema}

	active := v.activeTree(nestedRepeatSiteTree())
	site := active.tree.GetContainer("test-reference").GetList("site")["eu name a"]
	require.NotNil(t, site, "the active site is held under the key as written")
	require.Contains(t, site.GetList("slot"), "s5", "the active slot is held under the key as written")

	path := []string{"test-reference", "site", "eu", "name", "a", "slot", "s5", "id"}
	addressed, deepest, walked := active.keys.candidatePath(schema, active.tree, path)
	assert.Equal(t, []string{"test-reference", "site", "eu", "name", "a#1", "slot", "s5#1", "id"}, addressed)
	assert.True(t, walked)
	assert.Equal(t, "s5#1", deepest.key)

	// A path the active configuration does not hold is kept as it was.
	missing := []string{"test-reference", "site", "eu", "name", "z", "slot", "s5", "id"}
	kept, _, walkedMissing := active.keys.candidatePath(schema, active.tree, missing)
	assert.Equal(t, missing, kept)
	assert.False(t, walkedMissing)
}

// maskedPeer answers peer edge with its MD5 password set to the display
// placeholder, deactivated when inactive is true, or with a real password when
// masked is false.
func maskedPeer(inactive, masked bool) string {
	prefix := ""
	if inactive {
		prefix = "inactive: "
	}
	password := "s3cret-for-test"
	if masked {
		password = config.QuoteIfNeeded(config.SecretDataPlaceholder)
	}
	return "bgp {\n  " + prefix + "peer edge {\n    connection {\n      remote {\n        ip 192.0.2.1\n      }\n" +
		"      md5 {\n        password " + password + "\n      }\n    }\n" +
		"    session {\n      asn {\n        remote 65001\n      }\n    }\n  }\n}"
}

// holdsPlaceholderRefusal reports whether errs holds the masked-secret refusal.
func holdsPlaceholderRefusal(errs []ConfigValidationError) bool {
	return slices.ContainsFunc(errs, func(issue ConfigValidationError) bool {
		return strings.Contains(issue.Message, "holds a display placeholder")
	})
}

// TestEditorSecretChecksReadTheWholeCandidate proves the masked-secret guard
// reads deactivated blocks, which commit writes to the file. Method: a
// ze:sensitive leaf (bgp peer connection md5 password) set to the display
// placeholder inside an `inactive:` peer, through Validate and
// ValidateTransition; the same peer active, the control that the guard runs;
// and the deactivated peer with a real password, the control that the guard
// refuses only the placeholder.
//
// VALIDATES: validateCore runs RejectMaskedSecretLeaves over the parsed
// candidate, never over activeTree's pruned clone.
// PREVENTS: a commit writing the placeholder into a deactivated block of the
// file, which a later activate would deliver as the peer's real key.
// Break: pass active.tree instead of tree to RejectMaskedSecretLeaves in
// validateCore; the deactivated cases then read no refusal and go red.
func TestEditorSecretChecksReadTheWholeCandidate(t *testing.T) {
	v, err := NewConfigValidator()
	require.NoError(t, err)

	deactivated := maskedPeer(true, true)
	assert.True(t, holdsPlaceholderRefusal(v.Validate(deactivated).Errors), "Validate over a deactivated placeholder")
	assert.True(t, holdsPlaceholderRefusal(v.ValidateTransition("", deactivated).Errors), "ValidateTransition over a deactivated placeholder")

	active := maskedPeer(false, true)
	assert.True(t, holdsPlaceholderRefusal(v.Validate(active).Errors), "Validate over an active placeholder")
	assert.True(t, holdsPlaceholderRefusal(v.ValidateTransition("", active).Errors), "ValidateTransition over an active placeholder")

	genuine := maskedPeer(true, false)
	assert.False(t, holdsPlaceholderRefusal(v.Validate(genuine).Errors), "a real password is no placeholder")
	assert.False(t, holdsPlaceholderRefusal(v.ValidateTransition("", genuine).Errors), "a real password is no placeholder")
}
