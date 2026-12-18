// Design: docs/architecture/api/commands.md — per-command declarations: the kinds of show rib bgp's origin, rpki and stale keys
// Related: register_rib_filter_kinds.go — the three kinds under test

package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

// TestRIBFilterKindsAcceptOnlyTheirWords proves that the kinds of the
// `| limit origin`, `| limit rpki` and `| limit stale` keys of the bgp
// provider of show rib are registered once, each enumerates exactly its
// words, accepts each of them as typed, and refuses any other word as
// unknown: a word beside the set, another case, and a spelling the RFC 6811
// state parser elsewhere tolerates (`not_found`).
//
// VALIDATES: AC-2 of spec-show-rib-4-bgp-commands (C-1): origin takes igp,
// egp, incomplete; rpki takes valid, invalid, not-found; stale takes gr, llgr.
// PREVENTS: a `| limit` value outside the set reaching bgp-rib, where it
// would answer no rows instead of a refusal.
func TestRIBFilterKindsAcceptOnlyTheirWords(t *testing.T) {
	cases := []struct {
		kind    string
		words   []string
		refused []string
	}{
		{ValueKindBGPOrigin, []string{"igp", "egp", "incomplete"}, []string{"IGP", "?", "none", ""}},
		{ValueKindRPKIValidationState, []string{"valid", "invalid", "not-found"}, []string{"not_found", "notfound", "Valid", "unknown", ""}},
		{ValueKindBGPStale, []string{"gr", "llgr"}, []string{"GR", "stale", "1", ""}},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			kind, registered := command.LookupValueKind(tc.kind)
			require.True(t, registered, "the kind %s must be registered", tc.kind)
			require.NotNil(t, kind.Enumerate)
			assert.Equal(t, tc.words, kind.Enumerate())
			for _, word := range tc.words {
				canonical, verdict, _ := kind.Check(word)
				assert.Equal(t, command.ValueAccepted, verdict, "%s must accept %q", tc.kind, word)
				assert.Equal(t, word, canonical)
			}
			for _, word := range tc.refused {
				_, verdict, _ := kind.Check(word)
				assert.Equal(t, command.ValueUnknown, verdict, "%s must refuse %q", tc.kind, word)
			}
		})
	}
}
