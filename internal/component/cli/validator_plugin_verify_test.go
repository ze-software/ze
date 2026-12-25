package cli

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// repeatedStaticHop holds a deactivated next hop and an active one written
// under one address, so the candidate stores the active hop under the
// generated key "192.0.2.1#1".
const repeatedStaticHop = `static {
    table default {
        route 198.51.100.0/24 {
            next {
                inactive: hop 192.0.2.1 { }
                hop 192.0.2.1 { }
            }
        }
    }
}
`

// unknownStaticTable holds an active route in a table no routing-table entry
// defines, which only the static plugin's verifier refuses: YANG types the
// table name as a plain string.
const unknownStaticTable = `static {
    table nosuch {
        route 203.0.113.0/24 {
            next {
                hop 192.0.2.9 { }
            }
        }
    }
}
`

// deactivatedUnknownStaticTable is unknownStaticTable with the table
// deactivated, which the daemon never loads.
const deactivatedUnknownStaticTable = `static {
    inactive: table nosuch {
        route 203.0.113.0/24 {
            next {
                hop 192.0.2.9 { }
            }
        }
    }
}
`

// unknownTableRefusal is the text the static verifier refuses an active non-default
// table under top-level static with (internal/plugins/static/config.go nonDefaultStaticTableError).
const unknownTableRefusal = `static table "nosuch" is not allowed under top-level static`

// TestEditorValidateVerifiesActiveConfiguration proves the editor's Validate
// hands the plugin verifiers the configuration the daemon loads: the
// candidate with its deactivated entries pruned. Method: the static plugin's
// in-process verifier, which parses every hop key as an address and resolves
// every table name, over a deactivated hop beside an active hop at the same
// address; over an active route in an undefined table, the positive control
// that the verifier runs through Validate at all; and over that table
// deactivated.
//
// VALIDATES: Validate verifies activeTree's clone, in which the active hop is
// stored under the key it was written with and the deactivated table is
// absent, while an active entry the verifier refuses still blocks.
// PREVENTS: the editor (`show | errors`, live validation) refusing a config the
// daemon loads, with `invalid next-hop address "192.0.2.1#1"`, the verifier
// reading the generated key the candidate stores the repeat under, or with
// the refusal of a table the daemon never loads; and the absence assertions
// passing because no verifier ran.
// Break: pass tree instead of active to VerifyPluginConfig in Validate; the
// static verifier then reports the generated key and the deactivated table,
// and the first and third assertions go red. Dropping the VerifyPluginConfig
// loop from Validate turns the second red.
func TestEditorValidateVerifiesActiveConfiguration(t *testing.T) {
	v, err := NewConfigValidator()
	require.NoError(t, err)

	// The absence assertions below hold only over a config that parses, so
	// each anchors on the active tree validateCore answers for it.
	_, active, parseErr := v.validateCore(repeatedStaticHop)
	require.NoError(t, parseErr)
	route := active.tree.GetContainer("static").GetList("table")["default"].GetList("route")["198.51.100.0/24"]
	require.NotNil(t, route)
	next := route.GetContainer("next")
	require.NotNil(t, next)
	assert.Equal(t, []string{"192.0.2.1"}, slices.Sorted(maps.Keys(next.GetList("hop"))), "the active hop under the key as written")
	result := v.Validate(repeatedStaticHop)
	for _, issue := range result.Errors {
		assert.NotContains(t, issue.Message, "192.0.2.1#1", "a verifier read the generated storage key")
	}

	refused := v.Validate(unknownStaticTable)
	assert.True(t, slices.ContainsFunc(refused.Errors, func(issue ConfigValidationError) bool {
		return strings.Contains(issue.Message, unknownTableRefusal)
	}), "the static verifier must refuse an active route in an undefined table through Validate, got %v", refused.Errors)

	_, active, parseErr = v.validateCore(deactivatedUnknownStaticTable)
	require.NoError(t, parseErr)
	static := active.tree.GetContainer("static")
	require.NotNil(t, static)
	assert.Empty(t, static.GetList("table"), "the deactivated table is pruned")
	deactivated := v.Validate(deactivatedUnknownStaticTable)
	for _, issue := range deactivated.Errors {
		assert.NotContains(t, issue.Message, unknownTableRefusal, "a verifier judged a deactivated table")
	}
}

// TestEditorReportsPluginVerifyError proves the editor's filter over
// VerifyPluginConfig: only the copy relayed from the bgp extractor is dropped,
// and only when the editor's own pass already refused the config.
//
// VALIDATES: a relayed bgp extraction failure is skipped when the editor
// refused the config and added when it did not; a plugin block extraction
// failure and any other verifier error are always added.
// PREVENTS: the editor listing a bgp failure twice, and the editor calling a
// bgp tree the daemon cannot load valid because the relayed copy was its only
// report.
func TestEditorReportsPluginVerifyError(t *testing.T) {
	cause := errors.New("duplicate remote IP 1.1.1.1 in peer peer2 (already used by peer peer1)")
	relayed := &config.PluginExtractionError{Section: string(config.ConfigTypeBGP), Err: cause}
	pluginBlock := &config.PluginExtractionError{Err: errors.New(`plugin "x": internal plugin requires use`)}
	verifier := errors.New("bgp-rib: some verifier refusal")

	tests := []struct {
		name          string
		err           error
		editorRefused bool
		want          bool
	}{
		{"relayed bgp copy, editor refused", relayed, true, false},
		{"relayed bgp copy, editor found nothing", relayed, false, true},
		{"plugin block failure, editor refused", pluginBlock, true, true},
		{"plugin block failure, editor found nothing", pluginBlock, false, true},
		{"verifier error, editor refused", verifier, true, true},
		{"verifier error, editor found nothing", verifier, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := editorReportsPluginVerifyError(tt.err, tt.editorRefused); got != tt.want {
				t.Fatalf("editorReportsPluginVerifyError = %v, want %v", got, tt.want)
			}
		})
	}
}

// repeatedBGPPeer holds peer edge twice under one name and remote address,
// deactivated and then active, so the candidate stores the active peer under
// the generated key "edge#1"; the daemon prunes the deactivated one and loads
// the active peer as edge.
const repeatedBGPPeer = `bgp {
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
    session {
      asn {
        remote 65001
      }
    }
  }
}`

// duplicateBGPPeers holds two active peers at one remote address, which the
// editor's peer pass refuses.
const duplicateBGPPeers = `bgp {
  peer edge {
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
  peer core {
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
}`

// TestEditorWarnsForAnUnreadablePreviousConfig commits over a configuration that
// this build cannot read.
//
// VALIDATES: the editor says that nothing compared the commit with the earlier
// configuration, as a warning, which an operator who repairs that configuration
// can force. An earlier configuration that can be read draws no such warning.
// PREVENTS: a commit that is accepted as if it removed nothing, when the checks
// that need the earlier configuration did not run.
//
// MUTATION: remove the append of the unreadable text from ValidateTransition, and
// the first assertion is red. Append it to the errors, and the second is.
func TestEditorWarnsForAnUnreadablePreviousConfig(t *testing.T) {
	v, err := NewConfigValidator()
	require.NoError(t, err)
	isUncompared := func(issue ConfigValidationError) bool {
		return strings.Contains(issue.Message, "the previous configuration cannot be read, so Ze did not compare this commit with it")
	}
	const candidate = "bgp { router-id 1.2.3.4; }"

	result := v.ValidateTransition("bgp { no-such-setting red; }", candidate)
	assert.True(t, slices.ContainsFunc(result.Warnings, isUncompared), "warnings %v", result.Warnings)
	assert.False(t, slices.ContainsFunc(result.Errors, isUncompared), "errors %v", result.Errors)
	for _, previous := range []string{"", "bgp { router-id 1.2.3.3; }"} {
		assert.False(t, slices.ContainsFunc(v.ValidateTransition(previous, candidate).Warnings, isUncompared), "previous %q", previous)
	}
}

// TestEditorValidateTransitionJudgesActivePeers proves the editor's commit
// check judges the BGP peers the daemon loads: the candidate with its
// deactivated peers pruned. Method: ValidateTransition over a deactivated peer
// beside an active one under the same name and remote address, and, as the
// positive control that the duplicate check runs, over two active peers at one
// remote address.
//
// VALIDATES: validateCore runs validateWithYANG, whose checkDuplicateRemoteIPs
// reads every peer, over activeTree's clone, and hands that clone to
// bgpPeerErrors and sectionErrors, while two active peers at one address are
// still refused.
// PREVENTS: commit refusing a config the daemon loads with `duplicate remote IP
// 192.0.2.1 in peer edge#1 (already used by peer edge)`: the deactivated peer
// counted as a second session, and the active one named by its generated key.
// Break: pass tree instead of active to validateWithYANG in validateCore; the
// duplicate check then counts the deactivated peer and the first assertion
// goes red.
func TestEditorValidateTransitionJudgesActivePeers(t *testing.T) {
	v, err := NewConfigValidator()
	require.NoError(t, err)

	_, active, parseErr := v.validateCore(repeatedBGPPeer)
	require.NoError(t, parseErr)
	bgp := active.tree.GetContainer("bgp")
	require.NotNil(t, bgp)
	assert.Equal(t, []string{"edge"}, slices.Sorted(maps.Keys(bgp.GetList("peer"))), "the active peer under the name as written")

	result := v.ValidateTransition("", repeatedBGPPeer)
	for _, issue := range result.Errors {
		assert.NotContains(t, issue.Message, "duplicate remote IP", "a deactivated peer was judged as a second session")
		assert.NotContains(t, issue.Message, "edge#1", "a peer was named by its generated storage key")
	}

	refused := v.ValidateTransition("", duplicateBGPPeers)
	assert.True(t, slices.ContainsFunc(refused.Errors, func(issue ConfigValidationError) bool {
		return strings.Contains(issue.Message, "duplicate remote IP 192.0.2.1")
	}), "two active peers at one remote address must be refused, got %v", refused.Errors)
}
